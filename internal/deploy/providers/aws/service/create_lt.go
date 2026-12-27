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

package service

import (
	"context"
	"encoding/base64"
	"fmt"
	"strings"

	"lvx-deploy/internal/awsapierr"
	"lvx-deploy/internal/defaults"
	awstags "lvx-deploy/internal/deploy/providers/aws/tags"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/ec2"
	ec2types "github.com/aws/aws-sdk-go-v2/service/ec2/types"
)

// serviceRootVolumeGiB is the service instance root volume size. It must be at
// least as large as the AMI snapshot produced by image build (same constant).
func serviceRootVolumeGiB() int32 {
	return defaults.EC2TempWorkerEBSVolumeGiB
}

// launchTemplateName returns the canonical Launch Template name for the service.
func launchTemplateName(projectID, serviceID string) string {
	return defaults.ServiceAWSResourceName(projectID, serviceID)
}

// instanceProfileName returns the ARN-style instance profile name used in the LT.
// The instance profile was created by createIAMRole with the same name as the role.
func (d *Deployer) instanceProfileNameForLT() string {
	return iamInstanceProfileName(d.provider.ProjectID(), d.service.ID)
}

// createLaunchTemplate creates or reuses an EC2 Launch Template for the service.
//
// The LT carries the built image AMI, instance type from the service plan,
// IAM instance profile, security group, EBS root volume, and thin-boot user-data.
func (d *Deployer) createLaunchTemplate(ctx context.Context) error {
	if d.state.SecurityGroupID == "" {
		return fmt.Errorf("security group ID is not set; ensure the SG create step ran first")
	}

	ec2Client, err := d.ec2Client()
	if err != nil {
		return err
	}

	name := launchTemplateName(d.provider.ProjectID(), d.service.ID)
	instanceType := d.serviceInstanceType()

	amiID, err := d.launchTemplateAMI()
	if err != nil {
		return fmt.Errorf("failed to resolve AMI for instance type %q: %w", instanceType, err)
	}

	userData, err := d.buildUserData()
	if err != nil {
		return err
	}

	tagMap := awstags.WithName(d.lvxTagMap("launch_template", nil), name)
	rootGiB := serviceRootVolumeGiB()
	ltData := d.launchTemplateData(amiID, instanceType, userData, tagMap, name, rootGiB)

	if d.usesBuiltImage() {
		if existingID, _, _, resolveErr := d.resolveLaunchTemplateByName(ctx, ec2Client, name); resolveErr == nil && existingID != "" {
			d.state.LaunchTemplateID = existingID
			// Always publish a new $Latest when this step runs so userdata (CW agent)
			// and volume/AMI drift are applied. Audit readiness skips the step when
			// $Latest already matches the desired boot config.
			_, versionErr := ec2Client.CreateLaunchTemplateVersion(ctx, &ec2.CreateLaunchTemplateVersionInput{
				LaunchTemplateId:   aws.String(existingID),
				LaunchTemplateData: ltData,
			})
			if versionErr != nil {
				return fmt.Errorf("failed to create launch template version for AMI %s: %w", amiID, versionErr)
			}
			return nil
		}
	}

	out, err := ec2Client.CreateLaunchTemplate(ctx, &ec2.CreateLaunchTemplateInput{
		LaunchTemplateName: aws.String(name),
		TagSpecifications: awstags.EC2TagSpecifications(
			ec2types.ResourceTypeLaunchTemplate,
			tagMap,
		),
		LaunchTemplateData: ltData,
	})
	if err != nil {
		if awsapierr.HasCode(err, "InvalidLaunchTemplateName.AlreadyExistsException") {
			// Template already exists - resolve its ID.
			id, resolveErr := d.resolveLaunchTemplateIDByName(ctx, ec2Client, name)
			if resolveErr != nil {
				return fmt.Errorf("launch template %q already exists but could not be resolved: %w", name, resolveErr)
			}
			d.state.LaunchTemplateID = id
			return nil
		}
		return fmt.Errorf("failed to create launch template: %w", err)
	}

	if out.LaunchTemplate == nil || out.LaunchTemplate.LaunchTemplateId == nil {
		return fmt.Errorf("create launch template returned no ID")
	}

	d.state.LaunchTemplateID = aws.ToString(out.LaunchTemplate.LaunchTemplateId)
	return nil
}

func (d *Deployer) serviceInstanceType() string {
	return d.service.BoundImage.InstanceType
}

func (d *Deployer) launchTemplateAMI() (string, error) {
	amiID := strings.TrimSpace(d.service.BoundImage.AMIID)
	if amiID == "" {
		return "", fmt.Errorf("linked image %q has no launch image; ensure image build completed before deploy", d.service.Plan.ImageID)
	}
	return amiID, nil
}

func (d *Deployer) launchTemplateData(amiID, instanceType, userData string, tagMap map[string]string, name string, rootVolumeGiB int32) *ec2types.RequestLaunchTemplateData {
	return &ec2types.RequestLaunchTemplateData{
		ImageId:      aws.String(amiID),
		InstanceType: ec2types.InstanceType(instanceType),
		IamInstanceProfile: &ec2types.LaunchTemplateIamInstanceProfileSpecificationRequest{
			Name: aws.String(d.instanceProfileNameForLT()),
		},
		SecurityGroupIds: []string{d.state.SecurityGroupID},
		UserData:         aws.String(base64.StdEncoding.EncodeToString([]byte(userData))),
		BlockDeviceMappings: []ec2types.LaunchTemplateBlockDeviceMappingRequest{
			{
				DeviceName: aws.String("/dev/xvda"),
				Ebs: &ec2types.LaunchTemplateEbsBlockDeviceRequest{
					VolumeType:          ec2types.VolumeTypeGp3,
					VolumeSize:          aws.Int32(rootVolumeGiB),
					DeleteOnTermination: aws.Bool(true),
				},
			},
		},
		TagSpecifications: []ec2types.LaunchTemplateTagSpecificationRequest{
			{
				ResourceType: ec2types.ResourceTypeInstance,
				Tags:         awstags.ToEC2Tags(awstags.WithName(d.lvxTagMap("instance", nil), name)),
			},
		},
	}
}

func (d *Deployer) resolveLaunchTemplateByName(ctx context.Context, ec2Client EC2MutationAPI, name string) (id, amiID string, rootVolumeGiB int32, err error) {
	out, err := ec2Client.DescribeLaunchTemplates(ctx, &ec2.DescribeLaunchTemplatesInput{
		LaunchTemplateNames: []string{name},
	})
	if err != nil {
		return "", "", 0, err
	}
	if len(out.LaunchTemplates) == 0 || out.LaunchTemplates[0].LaunchTemplateId == nil {
		return "", "", 0, fmt.Errorf("launch template %q not found", name)
	}
	id = aws.ToString(out.LaunchTemplates[0].LaunchTemplateId)

	versions, err := ec2Client.DescribeLaunchTemplateVersions(ctx, &ec2.DescribeLaunchTemplateVersionsInput{
		LaunchTemplateId: aws.String(id),
		Versions:         []string{"$Latest"},
	})
	if err != nil || len(versions.LaunchTemplateVersions) == 0 {
		return id, "", 0, err
	}
	version := versions.LaunchTemplateVersions[0].LaunchTemplateData
	if version != nil {
		if version.ImageId != nil {
			amiID = aws.ToString(version.ImageId)
		}
		rootVolumeGiB = rootVolumeGiBFromLaunchTemplateData(version)
	}
	return id, amiID, rootVolumeGiB, nil
}

func rootVolumeGiBFromLaunchTemplateData(data *ec2types.ResponseLaunchTemplateData) int32 {
	if data == nil {
		return 0
	}
	for _, mapping := range data.BlockDeviceMappings {
		if mapping.Ebs == nil || mapping.Ebs.VolumeSize == nil {
			continue
		}
		return aws.ToInt32(mapping.Ebs.VolumeSize)
	}
	return 0
}

// resolveLaunchTemplateIDByName finds an existing LT by name.
func (d *Deployer) resolveLaunchTemplateIDByName(ctx context.Context, ec2Client EC2MutationAPI, name string) (string, error) {
	out, err := ec2Client.DescribeLaunchTemplates(ctx, &ec2.DescribeLaunchTemplatesInput{
		Filters: []ec2types.Filter{
			{Name: aws.String("launch-template-name"), Values: []string{name}},
		},
	})
	if err != nil {
		return "", fmt.Errorf("failed to describe launch template %q: %w", name, err)
	}
	if len(out.LaunchTemplates) == 0 || out.LaunchTemplates[0].LaunchTemplateId == nil {
		return "", fmt.Errorf("launch template %q not found", name)
	}
	return aws.ToString(out.LaunchTemplates[0].LaunchTemplateId), nil
}

// buildUserData returns the cloud-init user-data script that runs on first boot.
func (d *Deployer) buildUserData() (string, error) {
	if !d.usesBuiltImage() {
		return "", fmt.Errorf("linked image %q has no launch image; ensure image build completed before deploy", d.service.Plan.ImageID)
	}
	return d.buildImageUserData()
}

func (d *Deployer) buildImageUserData() (string, error) {
	// BoundImage.LaunchCommand once stored build-time docker CMD args (e.g. a model
	// path); never execute those here. Thin-boot always uses serviceContainerLauncher.
	bucket := d.provider.StagingBucket()
	if bucket == "" {
		return "", fmt.Errorf("project staging bucket is not set; ensure project storage is deployed before creating the service launch template")
	}
	logGroup := d.serviceLogGroupName()
	region := d.serviceRegion()
	projectID := d.provider.ProjectID()
	listen := d.listenPort()
	upstreamPort := d.containerPort()
	return renderCreateLTUserData(createLTUserDataVars{
		BootMarker:        serviceBootMarker,
		Region:            region,
		ServiceID:         d.service.ID,
		Bucket:            bucket,
		ProjectID:         projectID,
		TargetGroupARN:    d.state.TargetGroupARN,
		LogGroup:          logGroup,
		UsageLogGroup:     d.usageLogGroupName(),
		Listen:            fmt.Sprintf(":%d", listen),
		Upstream:          fmt.Sprintf("http://127.0.0.1:%d", upstreamPort),
		ContainerLauncher: serviceContainerLauncher,
		RetentionDays:     defaults.CloudWatchServiceLogRetentionDays,
	})
}
