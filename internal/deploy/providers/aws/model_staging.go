// Copyright 2026 Lucas Verdante
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//     http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

package aws

import (
	"context"
	"fmt"
	"lvx-deploy/internal/awsapierr"
	"lvx-deploy/internal/deploy/providers/aws/workers/modelstaging"
	"lvx-deploy/internal/deploy/providers/aws/workers/shared"
	"lvx-deploy/internal/types/common"
	"lvx-deploy/internal/types/state"

	"lvx-deploy/internal/clioutput"
	"strings"
	"time"

	"lvx-deploy/internal/defaults"
	"lvx-deploy/internal/deploy/deployment"
	awstags "lvx-deploy/internal/deploy/providers/aws/tags"
	"lvx-deploy/internal/staging/cloudwatch"

	awssdk "github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/cloudwatchlogs"
	"github.com/aws/aws-sdk-go-v2/service/ec2"
	ec2types "github.com/aws/aws-sdk-go-v2/service/ec2/types"
	"github.com/aws/aws-sdk-go-v2/service/iam"
	iamtypes "github.com/aws/aws-sdk-go-v2/service/iam/types"
	"github.com/aws/aws-sdk-go-v2/service/s3"
)

// firstQueuedModelID returns the model ID of the first QUEUED task in the queue.
func firstQueuedModelID(queue *common.StagingQueue) string {
	if queue == nil {
		return ""
	}
	for _, task := range queue.Tasks {
		if task.Status == common.StagingTaskStatusQueued && task.ModelID != "" {
			return task.ModelID
		}
	}
	return ""
}

// overlayRunningModelProgress copies each RUNNING task's worker-written progress.json
// onto the in-memory queue. Apply only after the queue write: the worker owns progress
// and the queue object must not carry it. Progress older than the task's start
// (left over from a previous attempt) is ignored; read errors are best-effort.
func overlayRunningModelProgress(ctx context.Context, s3Client shared.S3API, bucket string, queue *common.StagingQueue) {
	for i := range queue.Tasks {
		task := &queue.Tasks[i]
		if task.Status != common.StagingTaskStatusRunning || task.ModelID == "" {
			continue
		}
		prog, err := readStagingProgress(ctx, s3Client, bucket, defaults.ModelStagingProgressKey(task.ModelID))
		if err != nil || prog == nil {
			continue
		}
		if task.StartedAt != nil && (prog.UpdatedAt == nil || prog.UpdatedAt.Before(*task.StartedAt)) {
			continue
		}
		task.Progress = *prog
	}
}

// resetUnreadySucceededModelTasks re-queues SUCCEEDED tasks whose manifest is not
// present in S3. This handles stale queue state where a worker marked a task
// SUCCEEDED but the staged artifacts were never written or were removed.
func (p *Provider) resetUnreadySucceededModelTasks(
	ctx context.Context,
	s3Client shared.S3API,
	bucket string,
	queue *common.StagingQueue,
) error {
	for i := range queue.Tasks {
		task := &queue.Tasks[i]
		if task.Status != common.StagingTaskStatusSucceeded || task.ModelID == "" {
			continue
		}
		present, err := modelManifestPresent(ctx, s3Client, bucket, task.ModelID)
		if err != nil {
			return err
		}
		if present {
			continue
		}
		now := time.Now().UTC()
		task.Status = common.StagingTaskStatusQueued
		task.Phase = common.StagingPhasePending
		task.Error = nil
		task.Progress = common.StagingProgress{}
		task.CompletedAt = nil
		task.StartedAt = nil
		task.UpdatedAt = &now
	}
	return nil
}

// findLiveWorker returns the instance ID if the given EC2 instance is in a running or
// pending state, and an empty string if the instance no longer exists or has stopped.
func (p *Provider) findLiveWorker(ctx context.Context, region, instanceID string) (string, error) {
	if p.findLiveWorkerFn != nil {
		return p.findLiveWorkerFn(ctx, region, instanceID)
	}
	ec2Client := ec2.NewFromConfig(p.config, func(opts *ec2.Options) {
		opts.Region = region
	})

	out, err := ec2Client.DescribeInstances(ctx, &ec2.DescribeInstancesInput{
		InstanceIds: []string{instanceID},
		Filters: []ec2types.Filter{
			{Name: awssdk.String("instance-state-name"), Values: []string{"pending", "running"}},
		},
	})
	if err != nil {
		if awsapierr.HasCode(err, "InvalidInstanceID.NotFound") {
			return "", nil
		}
		return "", fmt.Errorf("DescribeInstances failed for %s: %w", instanceID, err)
	}

	for _, r := range out.Reservations {
		for _, inst := range r.Instances {
			if awssdk.ToString(inst.InstanceId) == instanceID {
				return instanceID, nil
			}
		}
	}

	return "", nil
}

// launchProjectStagingWorker creates the project-scoped IAM role and SG (if needed), then
// launches a single EC2 staging worker for the project. It returns the EC2 instance ID,
// CW log group name, CW log stream name, and the worker infrastructure that was used
// (either from existingInfra or newly created). If existingInfra carries previously-recorded
// names/IDs the corresponding create calls are skipped, eliminating redundant AWS round-trips
// on subsequent worker launches.
func (p *Provider) launchProjectStagingWorker(
	ctx context.Context,
	bucket, region, subnetID, hfSecretARN string,
	existingInfra *state.WorkerInfra,
	hooks *deployment.ModelStagingWorkerLaunchHooks,
) (string, string, string, *state.WorkerInfra, error) {
	workerName := defaults.ProjectModelStagingWorkerName(p.project.ID)
	workerID := modelstaging.ProjectModelWorkerID(p.project.ID)

	logGroupName := defaults.CloudWatchModelStagingLogGroup(p.project.ID)

	cwClient := cloudwatchlogs.NewFromConfig(p.config, func(opts *cloudwatchlogs.Options) {
		opts.Region = region
	})

	infra := &state.WorkerInfra{}
	hooks.Start()

	// 1. IAM role + instance profile - skip create if already recorded in state, but always refresh policy.
	hooks.Step(deployment.ModelStagingWorkerStepIAM)
	if existingInfra != nil && existingInfra.IAMRoleName != "" {
		infra.IAMRoleName = existingInfra.IAMRoleName
		infra.InstanceProfileName = existingInfra.InstanceProfileName
		if err := p.ensureProjectWorkerIAMPolicy(ctx, bucket, workerName, hfSecretARN); err != nil {
			return failModelStagingWorkerLaunch(hooks, deployment.ModelStagingWorkerStepIAM, fmt.Errorf("failed to update staging worker IAM policy: %w", err))
		}
	} else {
		profileName, err := p.createProjectWorkerIAM(ctx, bucket, workerName, hfSecretARN)
		if err != nil {
			return failModelStagingWorkerLaunch(hooks, deployment.ModelStagingWorkerStepIAM, fmt.Errorf("failed to create staging worker IAM role: %w", err))
		}
		infra.IAMRoleName = workerName
		infra.InstanceProfileName = profileName
	}
	hooks.Done(deployment.ModelStagingWorkerStepIAM)

	// 2–3. VPC lookup stays inside the security group step; it exists only to place that group.
	hooks.Step(deployment.ModelStagingWorkerStepSG)
	vpcID, err := p.vpcIDFromSubnet(ctx, region, subnetID)
	if err != nil {
		return failModelStagingWorkerLaunch(hooks, deployment.ModelStagingWorkerStepSG, fmt.Errorf("failed to resolve VPC for subnet %s: %w", subnetID, err))
	}

	existingSGID := ""
	if existingInfra != nil {
		existingSGID = existingInfra.SGID
	}
	sgID, err := p.ensureProjectWorkerSG(ctx, region, workerName, vpcID, existingSGID)
	if err != nil {
		return failModelStagingWorkerLaunch(hooks, deployment.ModelStagingWorkerStepSG, fmt.Errorf("failed to ensure staging worker security group: %w", err))
	}
	infra.SGID = sgID
	hooks.Done(deployment.ModelStagingWorkerStepSG)

	// 4. AMI resolve and instance launch share one step. CloudWatch failures stay warnings.
	hooks.Step(deployment.ModelStagingWorkerStepEC2)
	amiID, err := p.resolveLatestAL2023AMIForRegion(ctx, region)
	if err != nil {
		return failModelStagingWorkerLaunch(hooks, deployment.ModelStagingWorkerStepEC2, fmt.Errorf("failed to resolve AL2023 AMI in %s: %w", region, err))
	}

	// 5. Ensure CloudWatch log group exists - non-fatal.
	if cwErr := createOrEnsureLogGroup(ctx, cwClient, logGroupName); cwErr != nil {
		clioutput.WarnNotice(ctx, "could not create CloudWatch log group %s: %v", logGroupName, cwErr)
	}

	launchOrdinal := NextWorkerLaunchOrdinal(existingInfra)
	infra.WorkerLaunchCount = launchOrdinal
	logStreamName := cloudwatch.WorkerBootLogStream(WorkerKindModelStaging, launchOrdinal)

	// 6. UserData - task log streams are assigned on claim; boot uses model-staging-worker-NNN.
	userData := modelstaging.BuildUserData(bucket, defaults.S3KeyModelStagingQueue, region, p.project.ID, workerID, hfSecretARN, logGroupName, logStreamName)

	// 7. EC2 tags.
	tagMap := awstags.BuildLvxTagMap(awstags.Context{
		ProjectID: p.project.ID,
		Component: "project",
		Resource:  "ec2_instance",
		LinkedIDs: map[string]string{"lvx-deploy:lifecycle": "ephemeral"},
	})
	tagMap["Name"] = workerName

	ec2Client := ec2.NewFromConfig(p.config, func(opts *ec2.Options) {
		opts.Region = region
	})

	instanceType := p.project.ModelStagingWorkerType
	if instanceType == "" {
		instanceType = defaults.EC2TempWorkerInstanceTypeModelStaging
	}
	input := &ec2.RunInstancesInput{
		ImageId:          awssdk.String(amiID),
		InstanceType:     ec2types.InstanceType(instanceType),
		MinCount:         awssdk.Int32(1),
		MaxCount:         awssdk.Int32(1),
		SubnetId:         awssdk.String(subnetID),
		SecurityGroupIds: []string{infra.SGID},
		IamInstanceProfile: &ec2types.IamInstanceProfileSpecification{
			Name: awssdk.String(infra.InstanceProfileName),
		},
		UserData: awssdk.String(userData),
		BlockDeviceMappings: []ec2types.BlockDeviceMapping{
			{
				DeviceName: awssdk.String("/dev/xvda"),
				Ebs: &ec2types.EbsBlockDevice{
					VolumeSize:          awssdk.Int32(defaults.EC2TempWorkerEBSVolumeGiB),
					VolumeType:          ec2types.VolumeTypeGp3,
					DeleteOnTermination: awssdk.Bool(true),
				},
			},
		},
		MetadataOptions: &ec2types.InstanceMetadataOptionsRequest{
			HttpTokens:   ec2types.HttpTokensStateRequired,
			HttpEndpoint: ec2types.InstanceMetadataEndpointStateEnabled,
		},
		TagSpecifications: []ec2types.TagSpecification{
			{
				ResourceType: ec2types.ResourceTypeInstance,
				Tags:         awstags.ToEC2Tags(tagMap),
			},
		},
	}

	subnetCandidates := p.stagingWorkerSubnetCandidates(subnetID)
	offering := p.workerOfferingCheck(ctx, region)
	offering.ModelStaging = true
	instanceID, usedSubnet, failover, err := runWorkerInstances(ctx, ec2Client, input, subnetCandidates, offering)
	if err != nil {
		return failModelStagingWorkerLaunch(hooks, deployment.ModelStagingWorkerStepEC2, err)
	}
	hooks.Done(deployment.ModelStagingWorkerStepEC2)
	if hooks != nil {
		hooks.LaunchFailover = failover
	}
	hooks.Launched(usedSubnet, subnetID)

	// Create the boot log stream before the instance starts shipping logs - non-fatal.
	if cwErr := createLogStream(ctx, cwClient, logGroupName, logStreamName); cwErr != nil {
		clioutput.WarnNotice(ctx, "could not create CloudWatch log stream %s: %v", logStreamName, cwErr)
	}

	return instanceID, logGroupName, logStreamName, infra, nil
}

func failModelStagingWorkerLaunch(hooks *deployment.ModelStagingWorkerLaunchHooks, step string, err error) (string, string, string, *state.WorkerInfra, error) {
	hooks.Fail(step, err.Error())
	return "", "", "", nil, err
}

// vpcIDFromSubnet returns the VPC ID associated with the given subnet.
func (p *Provider) vpcIDFromSubnet(ctx context.Context, region, subnetID string) (string, error) {
	ec2Client := ec2.NewFromConfig(p.config, func(opts *ec2.Options) {
		opts.Region = region
	})

	out, err := ec2Client.DescribeSubnets(ctx, &ec2.DescribeSubnetsInput{
		SubnetIds: []string{subnetID},
	})
	if err != nil {
		return "", fmt.Errorf("DescribeSubnets failed: %w", err)
	}
	if len(out.Subnets) == 0 {
		return "", fmt.Errorf("subnet %s not found", subnetID)
	}

	return awssdk.ToString(out.Subnets[0].VpcId), nil
}

// createProjectWorkerIAM creates the IAM role and instance profile for the project staging worker.
// It returns the instance profile name.
func (p *Provider) createProjectWorkerIAM(ctx context.Context, bucket, workerName, hfSecretARN string) (string, error) {
	roleName := workerName
	profileName := workerName

	tagMap := awstags.BuildLvxTagMap(awstags.Context{
		ProjectID: p.project.ID,
		Component: "project",
		Resource:  "iam_role",
		LinkedIDs: map[string]string{"lvx-deploy:lifecycle": "ephemeral"},
	})
	iamTags := toProjectIAMTags(tagMap)

	// Create role (idempotent).
	_, err := p.iamClient.CreateRole(ctx, &iam.CreateRoleInput{
		RoleName:                 awssdk.String(roleName),
		AssumeRolePolicyDocument: awssdk.String(ec2TrustPolicyDoc),
		Tags:                     iamTags,
	})
	if err != nil && !isIAMEntityAlreadyExistsError(err) {
		return "", fmt.Errorf("CreateRole failed: %w", err)
	}

	// Attach SSM policy.
	_, err = p.iamClient.AttachRolePolicy(ctx, &iam.AttachRolePolicyInput{
		RoleName:  awssdk.String(roleName),
		PolicyArn: awssdk.String(ssmManagedPolicyARNConst),
	})
	if err != nil && !isIAMEntityAlreadyExistsError(err) {
		return "", fmt.Errorf("AttachRolePolicy (SSM) failed: %w", err)
	}

	// Inline policy: S3 staging bucket access + self-terminate.
	_, err = p.iamClient.PutRolePolicy(ctx, &iam.PutRolePolicyInput{
		RoleName:       awssdk.String(roleName),
		PolicyName:     awssdk.String("lvx-staging-access"),
		PolicyDocument: awssdk.String(buildProjectStagingWorkerS3Policy(bucket, p.project.ID, hfSecretARN)),
	})
	if err != nil {
		return "", fmt.Errorf("PutRolePolicy failed: %w", err)
	}

	// Create instance profile (idempotent).
	_, err = p.iamClient.CreateInstanceProfile(ctx, &iam.CreateInstanceProfileInput{
		InstanceProfileName: awssdk.String(profileName),
		Tags:                iamTags,
	})
	if err != nil && !isIAMEntityAlreadyExistsError(err) {
		return "", fmt.Errorf("CreateInstanceProfile failed: %w", err)
	}

	// Attach role to profile (idempotent).
	_, err = p.iamClient.AddRoleToInstanceProfile(ctx, &iam.AddRoleToInstanceProfileInput{
		InstanceProfileName: awssdk.String(profileName),
		RoleName:            awssdk.String(roleName),
	})
	if err != nil && !isIAMEntityAlreadyExistsError(err) {
		return "", fmt.Errorf("AddRoleToInstanceProfile failed: %w", err)
	}

	if err := waitForProjectInstanceProfileReadiness(ctx, p.iamClient, profileName, roleName); err != nil {
		return "", err
	}

	return profileName, nil
}

// ensureProjectWorkerIAMPolicy updates the inline IAM policy on an existing model staging worker role.
func (p *Provider) ensureProjectWorkerIAMPolicy(ctx context.Context, bucket, workerName, hfSecretARN string) error {
	_, err := p.iamClient.PutRolePolicy(ctx, &iam.PutRolePolicyInput{
		RoleName:       awssdk.String(workerName),
		PolicyName:     awssdk.String("lvx-staging-access"),
		PolicyDocument: awssdk.String(buildProjectStagingWorkerS3Policy(bucket, p.project.ID, hfSecretARN)),
	})
	if err != nil {
		return fmt.Errorf("PutRolePolicy failed: %w", err)
	}
	return nil
}

// createProjectWorkerSG creates (or finds the existing) security group for the project worker.
func (p *Provider) createProjectWorkerSG(ctx context.Context, region, workerName, vpcID string) (string, error) {
	ec2Client := ec2.NewFromConfig(p.config, func(opts *ec2.Options) {
		opts.Region = region
	})

	tagMap := awstags.BuildLvxTagMap(awstags.Context{
		ProjectID: p.project.ID,
		Component: "project",
		Resource:  "security_group",
		LinkedIDs: map[string]string{"lvx-deploy:lifecycle": "ephemeral"},
	})
	tagMap["Name"] = workerName

	createOut, err := ec2Client.CreateSecurityGroup(ctx, &ec2.CreateSecurityGroupInput{
		GroupName:   awssdk.String(workerName),
		Description: awssdk.String("LVX Deploy model staging worker"),
		VpcId:       awssdk.String(vpcID),
		TagSpecifications: []ec2types.TagSpecification{
			{
				ResourceType: ec2types.ResourceTypeSecurityGroup,
				Tags:         awstags.ToEC2Tags(tagMap),
			},
		},
	})
	if err != nil {
		if !isDuplicateSGError(err) {
			return "", fmt.Errorf("CreateSecurityGroup failed: %w", err)
		}

		// Find the existing SG by name and VPC.
		descOut, descErr := ec2Client.DescribeSecurityGroups(ctx, &ec2.DescribeSecurityGroupsInput{
			Filters: []ec2types.Filter{
				{Name: awssdk.String("group-name"), Values: []string{workerName}},
				{Name: awssdk.String("vpc-id"), Values: []string{vpcID}},
			},
		})
		if descErr != nil {
			return "", fmt.Errorf("DescribeSecurityGroups failed: %w", descErr)
		}
		if len(descOut.SecurityGroups) == 0 {
			return "", fmt.Errorf("security group %q not found in VPC %s", workerName, vpcID)
		}
		return awssdk.ToString(descOut.SecurityGroups[0].GroupId), nil
	}

	sgID := awssdk.ToString(createOut.GroupId)

	// Allow all egress.
	_, err = ec2Client.AuthorizeSecurityGroupEgress(ctx, &ec2.AuthorizeSecurityGroupEgressInput{
		GroupId: awssdk.String(sgID),
		IpPermissions: []ec2types.IpPermission{
			{
				IpProtocol: awssdk.String("-1"),
				IpRanges:   []ec2types.IpRange{{CidrIp: awssdk.String("0.0.0.0/0")}},
			},
		},
	})
	if err != nil && !isDuplicatePermissionError(err) {
		return "", fmt.Errorf("AuthorizeSecurityGroupEgress failed: %w", err)
	}

	return sgID, nil
}

// resolveLatestAL2023AMIForRegion finds the most recent Amazon Linux 2023 x86_64 AMI in
// the given region.
func (p *Provider) resolveLatestAL2023AMIForRegion(ctx context.Context, region string) (string, error) {
	ec2Client := ec2.NewFromConfig(p.config, func(opts *ec2.Options) {
		opts.Region = region
	})

	out, err := ec2Client.DescribeImages(ctx, &ec2.DescribeImagesInput{
		Owners: []string{"amazon"},
		Filters: []ec2types.Filter{
			{Name: awssdk.String("name"), Values: []string{"al2023-ami-2023*-kernel-*-x86_64"}},
			{Name: awssdk.String("state"), Values: []string{"available"}},
			{Name: awssdk.String("architecture"), Values: []string{"x86_64"}},
		},
	})
	if err != nil {
		return "", fmt.Errorf("DescribeImages failed: %w", err)
	}
	if len(out.Images) == 0 {
		return "", fmt.Errorf("no AL2023 AMIs found in region %s", region)
	}

	// Sort descending by creation date; pick the newest.
	images := out.Images
	for i := 1; i < len(images); i++ {
		for j := i; j > 0 && awssdk.ToString(images[j].CreationDate) > awssdk.ToString(images[j-1].CreationDate); j-- {
			images[j], images[j-1] = images[j-1], images[j]
		}
	}

	return awssdk.ToString(images[0].ImageId), nil
}

// modelManifestPresent reports whether the model staging manifest object exists in S3.
// This is an integrity/recovery signal for deliverables - not the orchestrator readiness
// oracle (see modelReadyInState).
func modelManifestPresent(ctx context.Context, s3Client shared.S3API, bucket, modelID string) (bool, error) {
	key := defaults.ModelManifestKey(modelID)
	_, err := s3Client.HeadObject(ctx, &s3.HeadObjectInput{
		Bucket: awssdk.String(bucket),
		Key:    awssdk.String(key),
	})
	if err == nil {
		return true, nil
	}
	if awsapierr.HasCode(err, "NotFound") || awsapierr.HasCode(err, "NoSuchKey") {
		return false, nil
	}
	return false, fmt.Errorf("HeadObject failed for model manifest %s: %w", key, err)
}

// --- IAM helpers (project-worker scoped; can't import from service package) ---

const ec2TrustPolicyDoc = `{
  "Version": "2012-10-17",
  "Statement": [{
    "Effect": "Allow",
    "Principal": {"Service": "ec2.amazonaws.com"},
    "Action": "sts:AssumeRole"
  }]
}`

const ssmManagedPolicyARNConst = "arn:aws:iam::aws:policy/AmazonSSMManagedInstanceCore"

// buildProjectStagingWorkerS3Policy builds the inline IAM policy document for the project
// staging worker.  It grants read/write access to the staging bucket and allows the instance
// to terminate itself.
func buildProjectStagingWorkerS3Policy(bucket, projectID, hfSecretARN string) string {
	secretStatement := ""
	if hfSecretARN != "" {
		secretStatement = fmt.Sprintf(`,
    {
      "Effect": "Allow",
      "Action": ["secretsmanager:GetSecretValue"],
      "Resource": %q
    }`, hfSecretARN)
	}
	return fmt.Sprintf(`{
  "Version": "2012-10-17",
  "Statement": [
    {
      "Effect": "Allow",
      "Action": ["s3:PutObject", "s3:GetObject", "s3:ListBucket", "s3:DeleteObject"],
      "Resource": [
        "arn:aws:s3:::%s",
        "arn:aws:s3:::%s/*"
      ]
    },
    {
      "Effect": "Allow",
      "Action": ["s3:GetObject"],
      "Resource": "*"
    },
    {
      "Effect": "Allow",
      "Action": "ec2:TerminateInstances",
      "Resource": "*",
      "Condition": {
        "StringEquals": {"ec2:ResourceTag/lvx-deploy:lifecycle": "ephemeral"}
      }
    },
    {
      "Effect": "Allow",
      "Action": [
        "logs:CreateLogGroup",
        "logs:CreateLogStream",
        "logs:PutLogEvents",
        "logs:DescribeLogStreams"
      ],
      "Resource": [
        %q,
        %q
      ]
    }%s
  ]
}`, bucket, bucket, defaults.CloudWatchLogGroupIAMResource(projectID, "model-staging"), defaults.CloudWatchLogGroupIAMResource(projectID, "model-staging")+":*", secretStatement)
}

// toProjectIAMTags converts a string map to the IAM Tag slice type.
func toProjectIAMTags(tagMap map[string]string) []iamtypes.Tag {
	keys := make([]string, 0, len(tagMap))
	for k := range tagMap {
		keys = append(keys, k)
	}
	// Sort for deterministic clioutput.
	for i := 1; i < len(keys); i++ {
		for j := i; j > 0 && keys[j] < keys[j-1]; j-- {
			keys[j], keys[j-1] = keys[j-1], keys[j]
		}
	}
	tags := make([]iamtypes.Tag, 0, len(keys))
	for _, k := range keys {
		kCopy := k
		vCopy := tagMap[k]
		tags = append(tags, iamtypes.Tag{Key: &kCopy, Value: &vCopy})
	}
	return tags
}

// waitForProjectInstanceProfileReadiness polls until the IAM instance profile has the
// expected role attached (needed before passing the profile to RunInstances).
func waitForProjectInstanceProfileReadiness(ctx context.Context, iamClient *iam.Client, profileName, roleName string) error {
	deadline := time.Now().Add(90 * time.Second)
	for time.Now().Before(deadline) {
		out, err := iamClient.GetInstanceProfile(ctx, &iam.GetInstanceProfileInput{
			InstanceProfileName: awssdk.String(profileName),
		})
		if err != nil {
			return fmt.Errorf("GetInstanceProfile failed: %w", err)
		}
		for _, r := range out.InstanceProfile.Roles {
			if awssdk.ToString(r.RoleName) == roleName {
				return nil
			}
		}
		time.Sleep(5 * time.Second)
	}
	return fmt.Errorf("timed out waiting for instance profile %s to become ready", profileName)
}

// isIAMEntityAlreadyExistsError returns true when the AWS error indicates that the IAM
// resource being created already exists (EntityAlreadyExists or LimitExceeded for profiles).
func isIAMEntityAlreadyExistsError(err error) bool {
	return awsapierr.HasCode(err, "EntityAlreadyExists") ||
		awsapierr.HasCode(err, "LimitExceeded")
}

// isDuplicateSGError returns true when the error code indicates an EC2 security group with
// the same name already exists in the VPC.
func isDuplicateSGError(err error) bool {
	return awsapierr.HasCode(err, "InvalidGroup.Duplicate")
}

// isDuplicatePermissionError returns true when an egress/ingress rule being added is already
// present on the security group.
func isDuplicatePermissionError(err error) bool {
	return awsapierr.HasCode(err, "InvalidPermission.Duplicate")
}

// isIAMProfilePropagationError returns true when EC2 rejects a RunInstances call because
// the IAM instance profile has not yet propagated globally.
func isIAMProfilePropagationError(err error) bool {
	if !awsapierr.HasCode(err, "InvalidParameterValue") {
		return false
	}
	return strings.Contains(strings.ToLower(err.Error()), "invalid iam instance profile name")
}
