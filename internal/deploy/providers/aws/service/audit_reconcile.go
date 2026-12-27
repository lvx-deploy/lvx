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
	"fmt"

	"lvx-deploy/internal/awsapierr"
	"lvx-deploy/internal/defaults"

	awssdk "github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/autoscaling"
	"github.com/aws/aws-sdk-go-v2/service/cloudwatchlogs"
	"github.com/aws/aws-sdk-go-v2/service/ec2"
	"github.com/aws/aws-sdk-go-v2/service/elasticloadbalancingv2"
	"github.com/aws/aws-sdk-go-v2/service/iam"
	"github.com/aws/aws-sdk-go-v2/service/s3"
)

// reconcileServiceStateAgainstAWS clears journal hints that no longer exist in AWS.
func (d *Deployer) reconcileServiceStateAgainstAWS(ctx context.Context) error {
	auditClients, err := d.clientsForRegion()
	if err != nil {
		return err
	}
	ec2Client := auditClients.EC2

	if d.state.SecurityGroupID != "" {
		out, err := ec2Client.DescribeSecurityGroups(ctx, &ec2.DescribeSecurityGroupsInput{
			GroupIds: []string{d.state.SecurityGroupID},
		})
		if err != nil {
			if awsapierr.NotFound(err) {
				d.state.SecurityGroupID = ""
			} else {
				return fmt.Errorf("failed to describe service security group %s: %w", d.state.SecurityGroupID, err)
			}
		} else if len(out.SecurityGroups) == 0 {
			d.state.SecurityGroupID = ""
		}
	}

	if d.state.LaunchTemplateID != "" {
		out, err := ec2Client.DescribeLaunchTemplates(ctx, &ec2.DescribeLaunchTemplatesInput{
			LaunchTemplateIds: []string{d.state.LaunchTemplateID},
		})
		if err != nil {
			if awsapierr.NotFound(err) {
				d.clearLaunchTemplateState()
			} else {
				return fmt.Errorf("failed to describe launch template %s: %w", d.state.LaunchTemplateID, err)
			}
		} else if len(out.LaunchTemplates) == 0 {
			d.clearLaunchTemplateState()
		}
	}

	auditClients, err = d.clientsForRegion()
	if err != nil {
		return err
	}
	elbv2Client := auditClients.ELBV2

	if d.state.TargetGroupARN != "" {
		out, err := elbv2Client.DescribeTargetGroups(ctx, &elasticloadbalancingv2.DescribeTargetGroupsInput{
			TargetGroupArns: []string{d.state.TargetGroupARN},
		})
		if err != nil {
			if awsapierr.NotFound(err) {
				d.state.TargetGroupARN = ""
				d.state.TargetGroupPort = 0
				d.state.TargetGroupPortOK = false
			} else {
				return fmt.Errorf("failed to describe target group %s: %w", d.state.TargetGroupARN, err)
			}
		} else if len(out.TargetGroups) == 0 {
			d.state.TargetGroupARN = ""
			d.state.TargetGroupPort = 0
			d.state.TargetGroupPortOK = false
		} else {
			tags, err := d.readELBV2Tags(ctx, elbv2Client, d.state.TargetGroupARN)
			if err != nil {
				return err
			}
			if !hasRequiredServiceTags(tags, d.provider.ProjectID(), d.service.ID) {
				d.state.TargetGroupARN = ""
				d.state.TargetGroupPort = 0
				d.state.TargetGroupPortOK = false
			} else {
				port := awssdk.ToInt32(out.TargetGroups[0].Port)
				d.state.TargetGroupPort = port
				d.state.TargetGroupPortOK = port == d.listenPort()
			}
		}
	}

	if d.state.SecurityGroupID != "" {
		if err := d.observeServiceSGListenPort(ctx); err != nil {
			return err
		}
	}

	auditClients, err = d.clientsForRegion()
	if err != nil {
		return err
	}
	iamClient := auditClients.IAM

	if d.state.IAMRoleARN != "" {
		roleName := roleNameFromARN(d.state.IAMRoleARN)
		if roleName == "" {
			d.state.IAMRoleARN = ""
		} else {
			_, err := iamClient.GetRole(ctx, &iam.GetRoleInput{
				RoleName: awssdk.String(roleName),
			})
			if isIAMNotFoundError(err) {
				d.state.IAMRoleARN = ""
			} else if err != nil {
				return fmt.Errorf("failed to look up IAM role %q for service reconcile: %w", roleName, err)
			}
		}
	}

	if d.state.LogGroupName != "" {
		cwClient := auditClients.Logs
		out, err := cwClient.DescribeLogGroups(ctx, &cloudwatchlogs.DescribeLogGroupsInput{
			LogGroupNamePrefix: awssdk.String(d.state.LogGroupName),
			Limit:              awssdk.Int32(5),
		})
		if err != nil {
			return fmt.Errorf("failed to describe log group %s for service reconcile: %w", d.state.LogGroupName, err)
		}
		found := false
		for _, group := range out.LogGroups {
			if awssdk.ToString(group.LogGroupName) == d.state.LogGroupName {
				found = true
				break
			}
		}
		if !found {
			d.state.LogGroupName = ""
		}
	}

	auditClients, err = d.clientsForRegion()
	if err != nil {
		return err
	}
	asgClient := auditClients.AutoScaling

	if d.state.AutoScalingGroupName != "" {
		out, err := asgClient.DescribeAutoScalingGroups(ctx, &autoscaling.DescribeAutoScalingGroupsInput{
			AutoScalingGroupNames: []string{d.state.AutoScalingGroupName},
		})
		if err != nil {
			return fmt.Errorf("failed to describe auto scaling group %q for service reconcile: %w", d.state.AutoScalingGroupName, err)
		}
		if len(out.AutoScalingGroups) == 0 {
			d.state.AutoScalingGroupName = ""
			d.state.ASGCapacityKnown = false
		}
	}

	if err := d.reconcileServiceAuthManifest(ctx); err != nil {
		return err
	}

	return nil
}

func (d *Deployer) reconcileServiceAuthManifest(ctx context.Context) error {
	bucket := d.provider.StagingBucket()
	if bucket == "" {
		d.state.AuthManifestPresent = false
		return nil
	}

	auditClients, err := d.clientsForRegion()
	if err != nil {
		return err
	}
	s3Client := auditClients.S3

	key := defaults.ServiceAuthManifestKey(d.service.ID)
	_, err = s3Client.HeadObject(ctx, &s3.HeadObjectInput{
		Bucket: awssdk.String(bucket),
		Key:    awssdk.String(key),
	})
	if err != nil {
		if awsapierr.NotFound(err) || awsapierr.HasCode(err, "NoSuchKey") || awsapierr.HasCode(err, "NotFound") {
			d.state.AuthManifestPresent = false
			return nil
		}
		return fmt.Errorf("head auth manifest s3://%s/%s: %w", bucket, key, err)
	}

	d.state.AuthManifestPresent = true
	return nil
}

func (d *Deployer) clearLaunchTemplateState() {
	d.state.LaunchTemplateID = ""
	d.state.LTRootVolumeKnown = false
	d.state.LTRootVolumeGiB = 0
	d.state.LTHasCloudWatchConfig = false
	d.state.LTHasServiceBootCommand = false
	d.state.LTHasAuthEnvConfig = false
}

// observeServiceSGListenPort sets SGHasListenPortIngress from live SG rules.
func (d *Deployer) observeServiceSGListenPort(ctx context.Context) error {
	d.state.SGHasListenPortIngress = false
	if d.state.SecurityGroupID == "" || d.state.ALBSecurityGroupID == "" {
		return nil
	}
	auditClients, err := d.clientsForRegion()
	if err != nil {
		return err
	}
	ec2Client := auditClients.EC2
	out, err := ec2Client.DescribeSecurityGroups(ctx, &ec2.DescribeSecurityGroupsInput{
		GroupIds: []string{d.state.SecurityGroupID},
	})
	if err != nil {
		if awsapierr.NotFound(err) {
			d.state.SecurityGroupID = ""
			return nil
		}
		return fmt.Errorf("describe security group %s: %w", d.state.SecurityGroupID, err)
	}
	if len(out.SecurityGroups) == 0 {
		return nil
	}
	wantPort := d.listenPort()
	albSG := d.state.ALBSecurityGroupID
	for _, perm := range out.SecurityGroups[0].IpPermissions {
		if awssdk.ToString(perm.IpProtocol) != "tcp" {
			continue
		}
		from := awssdk.ToInt32(perm.FromPort)
		to := awssdk.ToInt32(perm.ToPort)
		if wantPort < from || wantPort > to {
			continue
		}
		for _, pair := range perm.UserIdGroupPairs {
			if awssdk.ToString(pair.GroupId) == albSG {
				d.state.SGHasListenPortIngress = true
				return nil
			}
		}
	}
	return nil
}
