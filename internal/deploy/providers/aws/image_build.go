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
	"lvx-deploy/internal/deploy/deployment"
	"lvx-deploy/internal/deploy/providers/aws/workers/imagebuild"

	"lvx-deploy/internal/clioutput"
	"strings"
	"time"

	"lvx-deploy/internal/defaults"
	awstags "lvx-deploy/internal/deploy/providers/aws/tags"
	"lvx-deploy/internal/staging/readiness"
	"lvx-deploy/internal/types"
	"lvx-deploy/internal/types/common"
	"lvx-deploy/internal/types/plan"
	"lvx-deploy/internal/types/state"

	awssdk "github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/cloudwatchlogs"
	"github.com/aws/aws-sdk-go-v2/service/ec2"
	ec2types "github.com/aws/aws-sdk-go-v2/service/ec2/types"
	"github.com/aws/aws-sdk-go-v2/service/iam"
)

func promoteBuildTaskIfReady(ctx context.Context, ec2Client imagebuild.EC2API, task *common.StagingTask) (bool, error) {
	if task == nil {
		return false, nil
	}
	if task.Status != common.StagingTaskStatusQueued && task.Status != common.StagingTaskStatusRunning {
		return false, nil
	}
	ready, err := imageBuildArtifactReady(ctx, ec2Client, task)
	if err != nil {
		return false, err
	}
	if !ready {
		return false, nil
	}
	now := time.Now().UTC()
	task.Status = common.StagingTaskStatusSucceeded
	task.Phase = common.StagingPhaseCompleted
	task.CompletedAt = &now
	task.UpdatedAt = &now
	task.Error = nil
	return true, nil
}

func filterImagesNeedingBuild(
	ctx context.Context,
	ec2Client imagebuild.EC2API,
	images []plan.Image,
	stateModels []state.Model,
	stateImages []state.Image,
) ([]plan.Image, error) {
	stateMap := deployment.IndexStateImages(stateImages)

	var result []plan.Image
	for _, img := range images {
		if img.OnDeploy == common.ActionDelete || img.Resolved == nil {
			continue
		}
		if !readiness.ImageBuildModelReady(img, stateModels) {
			continue
		}
		if !readiness.ImageBuildRuntimeReady(img) {
			continue
		}
		si := stateMap[img.ID]
		if ready, err := imageAlreadyBuilt(ctx, ec2Client, img, si); err != nil {
			return nil, err
		} else if ready {
			continue
		}
		result = append(result, img)
	}
	return result, nil
}

func imageAlreadyBuilt(
	ctx context.Context,
	ec2Client imagebuild.EC2API,
	img plan.Image,
	si state.Image,
) (bool, error) {
	if img.Resolved == nil {
		return false, nil
	}
	if si.Status == state.ImageStatusReady &&
		si.Build.Destination.AMIID != "" &&
		si.Build.Destination.Fingerprint == img.Resolved.Fingerprint {
		task := imagebuild.BuildTaskFromState(si)
		return imageBuildIsReady(ctx, ec2Client, &task)
	}
	if si.Build.Status == common.StagingTaskStatusSucceeded &&
		si.Build.Destination.Fingerprint == img.Resolved.Fingerprint {
		task := imagebuild.BuildTaskFromState(si)
		return imageBuildIsReady(ctx, ec2Client, &task)
	}
	return false, nil
}

func hfSecretARNForProject(project *types.Project) string {
	if project == nil || project.StateProvider.AWS == nil {
		return ""
	}
	return project.StateProvider.AWS.Secrets.HuggingFace.CredentialsSecretARN
}

func (p *Provider) ecrRegistryURI(region string) (string, error) {
	if p.registryURIFn != nil {
		return p.registryURIFn(context.Background(), region)
	}
	if p.project == nil || p.project.StateProvider.AWS == nil {
		return "", fmt.Errorf("project AWS account ID is not configured")
	}
	accountID := strings.TrimSpace(p.project.StateProvider.AWS.AccountID)
	if accountID == "" {
		return "", fmt.Errorf("project AWS account ID is not configured")
	}
	return fmt.Sprintf("%s.dkr.ecr.%s.amazonaws.com", accountID, region), nil
}

func (p *Provider) launchImageBuildWorker(
	ctx context.Context,
	bucket, region, subnetID, imageID, instanceType, architecture string,
	existingInfra *state.WorkerInfra,
	task *common.StagingTask,
) (string, string, string, *state.WorkerInfra, error) {
	if task == nil || task.LogStreamName == "" {
		return "", "", "", nil, fmt.Errorf("image build log stream is not configured for %s", imageID)
	}
	workerName := defaults.ProjectImageBuildWorkerName(p.project.ID, imageID)
	logGroupName := defaults.CloudWatchImageBuildLogGroup(p.project.ID)
	taskKey := defaults.ImageBuildTaskKey(imageID)

	cwClient := cloudwatchlogs.NewFromConfig(p.config, func(opts *cloudwatchlogs.Options) {
		opts.Region = region
	})

	infra := &state.WorkerInfra{}

	sharedName := defaults.ProjectImageBuildSharedWorkerName(p.project.ID)
	// IAM creation can partially succeed even when a later call or the worker
	// launch fails. Preserve its deterministic identity for project teardown.
	infra.IAMRoleName = sharedName
	infra.InstanceProfileName = sharedName
	if existingInfra != nil &&
		existingInfra.IAMRoleName == sharedName &&
		existingInfra.InstanceProfileName != "" {
		infra.IAMRoleName = sharedName
		infra.InstanceProfileName = existingInfra.InstanceProfileName
		if err := p.ensureProjectImageBuildWorkerIAMPolicy(ctx, bucket, sharedName, hfSecretARNForProject(p.project)); err != nil {
			return "", "", "", infra, fmt.Errorf("failed to update image build worker IAM policy: %w", err)
		}
	} else {
		profileName, err := p.createProjectImageBuildWorkerIAM(ctx, bucket, sharedName, hfSecretARNForProject(p.project))
		if err != nil {
			return "", "", "", infra, fmt.Errorf("failed to create image build worker IAM role: %w", err)
		}
		infra.IAMRoleName = sharedName
		infra.InstanceProfileName = profileName
	}

	vpcID, err := p.vpcIDFromSubnet(ctx, region, subnetID)
	if err != nil {
		return "", "", "", infra, fmt.Errorf("failed to resolve VPC for subnet %s: %w", subnetID, err)
	}

	existingSGID := ""
	if existingInfra != nil {
		existingSGID = existingInfra.SGID
	}
	sgID, err := p.ensureProjectWorkerSG(ctx, region, sharedName, vpcID, existingSGID)
	if err != nil {
		return "", "", "", infra, fmt.Errorf("failed to ensure image build worker security group: %w", err)
	}
	infra.SGID = sgID

	amiID, err := p.resolveAMIForInstanceType(ctx, region, instanceType, architecture)
	if err != nil {
		return "", "", "", infra, fmt.Errorf("failed to resolve base AMI for %s in %s: %w", instanceType, region, err)
	}

	if cwErr := createOrEnsureLogGroup(ctx, cwClient, logGroupName); cwErr != nil {
		clioutput.WarnNotice(ctx, "could not create CloudWatch log group %s: %v", logGroupName, cwErr)
	}

	launchOrdinal := NextWorkerLaunchOrdinal(existingInfra)
	infra.WorkerLaunchCount = launchOrdinal
	logStreamName := task.LogStreamName

	hfSecretARN := ""
	if imagebuild.ImageBuildTaskNeedsHFToken(task) {
		hfSecretARN = p.huggingFaceSecretARN()
	}

	userData, err := imagebuild.BuildUserDataEncoded(
		bucket, taskKey, region, p.project.ID, imageID, logGroupName, logStreamName, hfSecretARN,
	)
	if err != nil {
		return "", "", "", infra, fmt.Errorf("failed to build image worker user data: %w", err)
	}

	tagMap := awstags.BuildLvxTagMap(awstags.Context{
		ProjectID: p.project.ID,
		Component: "image",
		Resource:  "ec2_instance",
		LinkedIDs: map[string]string{
			"lvx-deploy:lifecycle": "ephemeral",
			"lvx-deploy:image_id":  imageID,
		},
	})
	tagMap["Name"] = workerName

	ec2Client := ec2.NewFromConfig(p.config, func(opts *ec2.Options) {
		opts.Region = region
	})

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
	instanceID, usedSubnet, failover, err := runWorkerInstances(ctx, ec2Client, input, subnetCandidates, p.workerOfferingCheck(ctx, region))
	if err != nil {
		return "", "", "", infra, err
	}
	if usedSubnet != "" && usedSubnet != subnetID {
		if failover == deployment.WorkerLaunchFailoverAvailability {
			clioutput.InfoNotice(ctx, "image build worker launched in subnet %s (primary %s is in an availability zone that does not offer this instance type)", usedSubnet, subnetID)
		} else {
			clioutput.InfoNotice(ctx, "image build worker launched in subnet %s (primary %s lacked instance capacity)", usedSubnet, subnetID)
		}
	}

	// Create the boot log stream before the instance starts shipping logs - non-fatal.
	if cwErr := createLogStream(ctx, cwClient, logGroupName, logStreamName); cwErr != nil {
		clioutput.WarnNotice(ctx, "could not create CloudWatch log stream %s: %v", logStreamName, cwErr)
	}

	return instanceID, logGroupName, logStreamName, infra, nil
}

func (p *Provider) resolveAMIForInstanceType(ctx context.Context, region, instanceType, architecture string) (string, error) {
	ec2Client := ec2.NewFromConfig(p.config, func(opts *ec2.Options) {
		opts.Region = region
	})

	paramName := buildAMIParameterName(instanceType)
	arch := strings.TrimSpace(architecture)
	if arch == "" {
		return "", fmt.Errorf("CPU architecture is required for instance type %q", instanceType)
	}

	out, err := ec2Client.DescribeImages(ctx, &ec2.DescribeImagesInput{
		Filters: []ec2types.Filter{
			{Name: awssdk.String("name"), Values: []string{paramName}},
			{Name: awssdk.String("owner-alias"), Values: []string{"amazon"}},
			{Name: awssdk.String("state"), Values: []string{"available"}},
			{Name: awssdk.String("architecture"), Values: []string{arch}},
		},
	})
	if err != nil {
		return "", fmt.Errorf("DescribeImages failed: %w", err)
	}
	if len(out.Images) == 0 {
		return "", fmt.Errorf("no AMI found matching name pattern %q for instance type %q", paramName, instanceType)
	}

	best := out.Images[0]
	for _, img := range out.Images[1:] {
		if awssdk.ToString(img.CreationDate) > awssdk.ToString(best.CreationDate) {
			best = img
		}
	}
	return awssdk.ToString(best.ImageId), nil
}

func buildAMIParameterName(instanceType string) string {
	it := strings.ToLower(instanceType)
	if strings.HasPrefix(it, "g") || strings.HasPrefix(it, "p") {
		return "Deep Learning Base OSS Nvidia Driver GPU AMI (Amazon Linux 2023) *"
	}
	return "al2023-ami-2023.*-kernel-*-x86_64"
}

func (p *Provider) createProjectImageBuildWorkerIAM(ctx context.Context, bucket, workerName, hfSecretARN string) (string, error) {
	tagMap := awstags.BuildLvxTagMap(awstags.Context{
		ProjectID: p.project.ID,
		Component: "project",
		Resource:  "iam_role",
		LinkedIDs: map[string]string{"lvx-deploy:lifecycle": "ephemeral"},
	})
	iamTags := toProjectIAMTags(tagMap)

	_, err := p.iamClient.CreateRole(ctx, &iam.CreateRoleInput{
		RoleName:                 awssdk.String(workerName),
		AssumeRolePolicyDocument: awssdk.String(ec2TrustPolicyDoc),
		Tags:                     iamTags,
	})
	if err != nil && !isIAMEntityAlreadyExistsError(err) {
		return "", fmt.Errorf("CreateRole failed: %w", err)
	}

	_, err = p.iamClient.AttachRolePolicy(ctx, &iam.AttachRolePolicyInput{
		RoleName:  awssdk.String(workerName),
		PolicyArn: awssdk.String(ssmManagedPolicyARNConst),
	})
	if err != nil && !isIAMEntityAlreadyExistsError(err) {
		return "", fmt.Errorf("AttachRolePolicy (SSM) failed: %w", err)
	}

	_, err = p.iamClient.PutRolePolicy(ctx, &iam.PutRolePolicyInput{
		RoleName:       awssdk.String(workerName),
		PolicyName:     awssdk.String("lvx-image-build-access"),
		PolicyDocument: awssdk.String(buildProjectImageBuildWorkerPolicy(bucket, p.project.ID, hfSecretARN)),
	})
	if err != nil {
		return "", fmt.Errorf("PutRolePolicy failed: %w", err)
	}

	_, err = p.iamClient.CreateInstanceProfile(ctx, &iam.CreateInstanceProfileInput{
		InstanceProfileName: awssdk.String(workerName),
		Tags:                iamTags,
	})
	if err != nil && !isIAMEntityAlreadyExistsError(err) {
		return "", fmt.Errorf("CreateInstanceProfile failed: %w", err)
	}

	_, err = p.iamClient.AddRoleToInstanceProfile(ctx, &iam.AddRoleToInstanceProfileInput{
		InstanceProfileName: awssdk.String(workerName),
		RoleName:            awssdk.String(workerName),
	})
	if err != nil && !isIAMEntityAlreadyExistsError(err) {
		return "", fmt.Errorf("AddRoleToInstanceProfile failed: %w", err)
	}

	if err := waitForProjectInstanceProfileReadiness(ctx, p.iamClient, workerName, workerName); err != nil {
		return "", err
	}
	return workerName, nil
}

func (p *Provider) ensureProjectImageBuildWorkerIAMPolicy(ctx context.Context, bucket, workerName, hfSecretARN string) error {
	_, err := p.iamClient.PutRolePolicy(ctx, &iam.PutRolePolicyInput{
		RoleName:       awssdk.String(workerName),
		PolicyName:     awssdk.String("lvx-image-build-access"),
		PolicyDocument: awssdk.String(buildProjectImageBuildWorkerPolicy(bucket, p.project.ID, hfSecretARN)),
	})
	if err != nil {
		return fmt.Errorf("PutRolePolicy failed: %w", err)
	}
	return nil
}

func buildProjectImageBuildWorkerPolicy(bucket, projectID, hfSecretARN string) string {
	hfStatement := ""
	if strings.TrimSpace(hfSecretARN) != "" {
		hfStatement = fmt.Sprintf(`,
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
      "Action": "ec2:TerminateInstances",
      "Resource": "*",
      "Condition": {"StringEquals": {"ec2:ResourceTag/lvx-deploy:managed": "true"}}
    },
    {
      "Effect": "Allow",
      "Action": "ecr:GetAuthorizationToken",
      "Resource": "*"
    },
    {
      "Effect": "Allow",
      "Action": [
        "ecr:BatchCheckLayerAvailability",
        "ecr:GetDownloadUrlForLayer",
        "ecr:BatchGetImage",
        "ecr:DescribeRepositories",
        "ecr:DescribeImages",
        "ecr:CreateRepository",
        "ecr:BatchImportUpstreamImage"
      ],
      "Resource": "*"
    },
    {
      "Effect": "Allow",
      "Action": [
        "ec2:CreateImage",
        "ec2:DescribeImages",
        "ec2:CreateTags",
        "ec2:DescribeInstances"
      ],
      "Resource": "*"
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
}`, bucket, bucket, defaults.CloudWatchLogGroupIAMResource(projectID, "image-build"), defaults.CloudWatchLogGroupIAMResource(projectID, "image-build")+":*", hfStatement)
}
