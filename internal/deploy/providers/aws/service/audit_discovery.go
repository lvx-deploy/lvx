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
	"net/url"
	"strings"

	"lvx-deploy/internal/defaults"
	awstags "lvx-deploy/internal/deploy/providers/aws/tags"

	awssdk "github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/autoscaling"
	asgfilter "github.com/aws/aws-sdk-go-v2/service/autoscaling/types"
	"github.com/aws/aws-sdk-go-v2/service/cloudwatchlogs"
	"github.com/aws/aws-sdk-go-v2/service/ec2"
	ec2types "github.com/aws/aws-sdk-go-v2/service/ec2/types"
	"github.com/aws/aws-sdk-go-v2/service/elasticloadbalancingv2"
	"github.com/aws/aws-sdk-go-v2/service/iam"
)

// discoverServiceResources performs live AWS tag-based scans to fill in any
// resource IDs/ARNs that were not already populated from the journal.
// Discovered values overwrite empty fields - they do NOT replace non-empty journal hints.
func (d *Deployer) discoverServiceResources(ctx context.Context) error {
	if err := d.discoverServiceEC2Resources(ctx); err != nil {
		return err
	}

	if err := d.discoverServiceELBV2Resources(ctx); err != nil {
		return err
	}

	if err := d.discoverServiceIAMRole(ctx); err != nil {
		return err
	}

	if err := d.discoverServiceLogGroup(ctx); err != nil {
		return err
	}

	if err := d.discoverUsageLogGroup(ctx); err != nil {
		return err
	}

	if err := d.discoverServiceASG(ctx); err != nil {
		return err
	}
	return d.discoverServiceASGScalingPolicy(ctx)
}

// discoverServiceEC2Resources discovers the service SG and Launch Template by tags.
func (d *Deployer) discoverServiceEC2Resources(ctx context.Context) error {
	auditClients, err := d.clientsForRegion()
	if err != nil {
		return err
	}
	ec2Client := auditClients.EC2
	filters := d.serviceTagFilters()

	if d.state.SecurityGroupID == "" {
		out, err := ec2Client.DescribeSecurityGroups(ctx, &ec2.DescribeSecurityGroupsInput{
			Filters: filters,
		})
		if err != nil {
			return fmt.Errorf("failed to discover tagged security groups for service: %w", err)
		}
		if len(out.SecurityGroups) > 0 && out.SecurityGroups[0].GroupId != nil {
			d.state.SecurityGroupID = *out.SecurityGroups[0].GroupId
		}
	}

	if d.state.LaunchTemplateID == "" {
		out, err := ec2Client.DescribeLaunchTemplates(ctx, &ec2.DescribeLaunchTemplatesInput{
			Filters: filters,
		})
		if err != nil {
			return fmt.Errorf("failed to discover tagged launch templates for service: %w", err)
		}
		if len(out.LaunchTemplates) > 0 && out.LaunchTemplates[0].LaunchTemplateId != nil {
			d.state.LaunchTemplateID = *out.LaunchTemplates[0].LaunchTemplateId
		}
	}

	if d.state.LaunchTemplateID != "" {
		if err := d.discoverLaunchTemplateRootVolume(ctx, ec2Client); err != nil {
			return err
		}
	}

	return nil
}

func (d *Deployer) discoverLaunchTemplateRootVolume(ctx context.Context, ec2Client EC2AuditAPI) error {
	versions, err := ec2Client.DescribeLaunchTemplateVersions(ctx, &ec2.DescribeLaunchTemplateVersionsInput{
		LaunchTemplateId: awssdk.String(d.state.LaunchTemplateID),
		Versions:         []string{"$Latest"},
	})
	if err != nil {
		return fmt.Errorf("failed to describe launch template %s versions: %w", d.state.LaunchTemplateID, err)
	}
	if len(versions.LaunchTemplateVersions) == 0 {
		return nil
	}
	data := versions.LaunchTemplateVersions[0].LaunchTemplateData
	vol := rootVolumeGiBFromLaunchTemplateData(data)
	d.state.LTRootVolumeKnown = true
	d.state.LTRootVolumeGiB = vol
	raw := launchTemplateUserDataBytes(data)
	d.state.LTHasCloudWatchConfig = launchTemplateUserDataHasCloudWatch(raw, d.serviceLogGroupName())
	d.state.LTHasServiceBootCommand = launchTemplateUserDataHasServiceBoot(raw)
	d.state.LTHasAuthEnvConfig = launchTemplateUserDataHasAuthEnv(raw)
	return nil
}

func launchTemplateUserDataBytes(data *ec2types.ResponseLaunchTemplateData) []byte {
	if data == nil || data.UserData == nil {
		return nil
	}
	raw, err := base64.StdEncoding.DecodeString(awssdk.ToString(data.UserData))
	if err != nil {
		// Some APIs return already-decoded userdata in tests/fakes.
		return []byte(awssdk.ToString(data.UserData))
	}
	return raw
}

func launchTemplateUserDataHasCloudWatch(raw []byte, logGroup string) bool {
	if len(raw) == 0 || logGroup == "" {
		return false
	}
	text := string(raw)
	return strings.Contains(text, logGroup) && strings.Contains(text, "LVX_LOG_GROUP")
}

func launchTemplateUserDataHasServiceBoot(raw []byte) bool {
	if len(raw) == 0 {
		return false
	}
	text := string(raw)
	return strings.Contains(text, serviceContainerLauncher) && strings.Contains(text, serviceBootMarker)
}

func launchTemplateUserDataHasAuthEnv(raw []byte) bool {
	if len(raw) == 0 {
		return false
	}
	text := string(raw)
	return strings.Contains(text, "LVX_SERVICE_ID") &&
		strings.Contains(text, "LVX_BUCKET") &&
		strings.Contains(text, "lvx-auth") &&
		strings.Contains(text, serviceBootMarker)
}

func (d *Deployer) discoverServiceLogGroup(ctx context.Context) error {
	groupName := d.serviceLogGroupName()
	if groupName == "" {
		return nil
	}
	if d.state.LogGroupName == groupName {
		return nil
	}

	auditClients, err := d.clientsForRegion()
	if err != nil {
		return err
	}
	cwClient := auditClients.Logs
	out, err := cwClient.DescribeLogGroups(ctx, &cloudwatchlogs.DescribeLogGroupsInput{
		LogGroupNamePrefix: awssdk.String(groupName),
		Limit:              awssdk.Int32(5),
	})
	if err != nil {
		return fmt.Errorf("failed to describe log groups for service discovery: %w", err)
	}
	for _, group := range out.LogGroups {
		name := awssdk.ToString(group.LogGroupName)
		if name == groupName {
			d.state.LogGroupName = name
			return nil
		}
	}
	return nil
}

// discoverServiceELBV2Resources discovers the service Target Group and bootstrap
// listener rule via tag scans. ELBv2 does not support server-side tag filtering
// on DescribeTargetGroups, so we iterate and check tags separately.
func (d *Deployer) discoverServiceELBV2Resources(ctx context.Context) error {
	auditClients, err := d.clientsForRegion()
	if err != nil {
		return err
	}
	elbv2Client := auditClients.ELBV2

	if d.state.TargetGroupARN == "" {
		out, err := elbv2Client.DescribeTargetGroups(ctx, &elasticloadbalancingv2.DescribeTargetGroupsInput{})
		if err != nil {
			return fmt.Errorf("failed to list target groups for service discovery: %w", err)
		}

		for _, tg := range out.TargetGroups {
			if tg.TargetGroupArn == nil {
				continue
			}

			arn := *tg.TargetGroupArn
			tags, err := d.readELBV2Tags(ctx, elbv2Client, arn)
			if err != nil {
				return err
			}
			if hasRequiredServiceTags(tags, d.provider.ProjectID(), d.service.ID) {
				d.state.TargetGroupARN = arn
				break
			}
		}
	}

	if d.state.BootstrapListenerRuleARN == "" && d.state.ListenerARN != "" {
		if err := d.discoverBootstrapListenerRule(ctx, elbv2Client); err != nil {
			return err
		}
	}

	return nil
}

// discoverServiceIAMRole discovers the service IAM role.
// IAM does not support server-side tag filtering for ListRoles, so we use a
// predictable naming convention: lvx-<serviceID> (service IDs already include srv-).
// If the journal already has an ARN, we verify via GetRole(name-from-ARN).
func (d *Deployer) discoverServiceIAMRole(ctx context.Context) error {
	auditClients, err := d.clientsForRegion()
	if err != nil {
		return err
	}
	iamClient := auditClients.IAM

	d.state.AuthPolicyPresent = false
	d.state.LogsPolicyUsageOK = false

	// Determine role name: extract from ARN if we have one, otherwise use convention.
	roleName := roleNameFromARN(d.state.IAMRoleARN)
	if roleName == "" {
		roleName = defaults.ServiceAWSResourceName(d.provider.ProjectID(), d.service.ID)
	}

	out, err := iamClient.GetRole(ctx, &iam.GetRoleInput{
		RoleName: awssdk.String(roleName),
	})
	if err != nil {
		// NoSuchEntity means the role doesn't exist yet - not an error for audit.
		if isIAMNotFoundError(err) {
			return nil
		}
		return fmt.Errorf("failed to look up IAM role %q for service: %w", roleName, err)
	}

	if out.Role != nil && out.Role.Arn != nil {
		d.state.IAMRoleARN = *out.Role.Arn
	}

	authPol, polErr := iamClient.GetRolePolicy(ctx, &iam.GetRolePolicyInput{
		RoleName:   awssdk.String(roleName),
		PolicyName: awssdk.String(serviceAuthInlinePolicyName),
	})
	if polErr == nil {
		doc := awssdk.ToString(authPol.PolicyDocument)
		d.state.AuthPolicyPresent = policyDocumentMentions(doc, ".lvx-deploy/scaling/"+d.service.ID+"/*") &&
			policyDocumentMentions(doc, "cloudwatch:PutMetricData") &&
			policyDocumentMentions(doc, "elasticloadbalancing:DescribeTargetHealth")
	} else if !isIAMNotFoundError(polErr) {
		return fmt.Errorf("failed to look up auth inline policy on role %q: %w", roleName, polErr)
	}

	logsPol, logsErr := iamClient.GetRolePolicy(ctx, &iam.GetRolePolicyInput{
		RoleName:   awssdk.String(roleName),
		PolicyName: awssdk.String(serviceLogsInlinePolicyName),
	})
	if logsErr == nil {
		d.state.LogsPolicyUsageOK = policyDocumentMentions(awssdk.ToString(logsPol.PolicyDocument), d.usageLogGroupName())
	} else if !isIAMNotFoundError(logsErr) {
		return fmt.Errorf("failed to look up CloudWatch Logs inline policy on role %q: %w", roleName, logsErr)
	}

	return nil
}

// policyDocumentMentions reports whether a URL-encoded IAM policy document (as returned
// by GetRolePolicy) contains substr.
func policyDocumentMentions(doc, substr string) bool {
	if decoded, err := url.QueryUnescape(doc); err == nil {
		doc = decoded
	}
	return substr != "" && strings.Contains(doc, substr)
}

// discoverServiceASG discovers the service Auto Scaling Group and records its
// live capacity so audit readiness can force a reconcile on scaling drift.
func (d *Deployer) discoverServiceASG(ctx context.Context) error {
	auditClients, err := d.clientsForRegion()
	if err != nil {
		return err
	}
	asgClient := auditClients.AutoScaling

	var group *asgfilter.AutoScalingGroup
	if d.state.AutoScalingGroupName != "" {
		out, err := asgClient.DescribeAutoScalingGroups(ctx, &autoscaling.DescribeAutoScalingGroupsInput{
			AutoScalingGroupNames: []string{d.state.AutoScalingGroupName},
		})
		if err != nil {
			return fmt.Errorf("failed to describe auto scaling group %q: %w", d.state.AutoScalingGroupName, err)
		}
		if len(out.AutoScalingGroups) > 0 {
			group = &out.AutoScalingGroups[0]
		}
	} else {
		out, err := asgClient.DescribeAutoScalingGroups(ctx, &autoscaling.DescribeAutoScalingGroupsInput{
			Filters: d.asgTagFilters(),
		})
		if err != nil {
			return fmt.Errorf("failed to discover tagged auto scaling group for service: %w", err)
		}
		if len(out.AutoScalingGroups) > 0 {
			group = &out.AutoScalingGroups[0]
		}
	}

	if group == nil {
		d.state.ASGCapacityKnown = false
		return nil
	}

	d.state.AutoScalingGroupName = awssdk.ToString(group.AutoScalingGroupName)
	d.state.ASGCapacityKnown = true
	d.state.ASGMinSize = awssdk.ToInt32(group.MinSize)
	d.state.ASGMaxSize = awssdk.ToInt32(group.MaxSize)
	d.state.ASGDesiredCapacity = awssdk.ToInt32(group.DesiredCapacity)
	d.state.ASGHealthCheckGracePeriod = awssdk.ToInt32(group.HealthCheckGracePeriod)
	return nil
}

// serviceTagFilters returns EC2 filters for resources tagged by this service.
func (d *Deployer) serviceTagFilters() []ec2types.Filter {
	return []ec2types.Filter{
		{Name: awssdk.String(awstags.TagFilterName("managed")), Values: []string{"true"}},
		{Name: awssdk.String(awstags.TagFilterName("project_id")), Values: []string{d.provider.ProjectID()}},
		{Name: awssdk.String(awstags.TagFilterName("component")), Values: []string{"service"}},
		{Name: awssdk.String(awstags.TagFilterName("service_id")), Values: []string{d.service.ID}},
	}
}

// asgTagFilters returns AutoScaling filters for this service's ASG.
func (d *Deployer) asgTagFilters() []asgfilter.Filter {
	return []asgfilter.Filter{
		{Name: awssdk.String(awstags.TagFilterName("managed")), Values: []string{"true"}},
		{Name: awssdk.String(awstags.TagFilterName("project_id")), Values: []string{d.provider.ProjectID()}},
		{Name: awssdk.String(awstags.TagFilterName("component")), Values: []string{"service"}},
		{Name: awssdk.String(awstags.TagFilterName("service_id")), Values: []string{d.service.ID}},
	}
}

// hasRequiredServiceTags returns true when the tags identify this service's resources.
func hasRequiredServiceTags(tags map[string]string, projectID, serviceID string) bool {
	if len(tags) == 0 {
		return false
	}
	return awstags.BelongsToDeployProject(tags, projectID) &&
		awstags.TagValue(tags, "component") == "service" &&
		awstags.TagValue(tags, "service_id") == serviceID
}

// readELBV2Tags fetches the tag map for a single ELBv2 resource ARN.
func (d *Deployer) readELBV2Tags(ctx context.Context, client ELBV2AuditAPI, arn string) (map[string]string, error) {
	out, err := client.DescribeTags(ctx, &elasticloadbalancingv2.DescribeTagsInput{
		ResourceArns: []string{arn},
	})
	if err != nil {
		return nil, fmt.Errorf("failed to describe ELBv2 tags for %s: %w", arn, err)
	}

	tags := map[string]string{}
	for _, desc := range out.TagDescriptions {
		for _, t := range desc.Tags {
			if t.Key != nil && t.Value != nil {
				tags[*t.Key] = *t.Value
			}
		}
	}
	return tags, nil
}

// roleNameFromARN extracts the role name from an IAM role ARN.
// Returns "" if the ARN is empty or malformed.
func roleNameFromARN(arn string) string {
	if arn == "" {
		return ""
	}
	// Format: arn:aws:iam::<account-id>:role/<role-name>
	parts := strings.Split(arn, ":")
	if len(parts) < 6 {
		return ""
	}
	resourcePart := parts[5]
	if !strings.HasPrefix(resourcePart, "role/") {
		return ""
	}
	return strings.TrimPrefix(resourcePart, "role/")
}

// isIAMNotFoundError reports whether an IAM error means the resource was not found.
func isIAMNotFoundError(err error) bool {
	if err == nil {
		return false
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "nosuchentity") ||
		strings.Contains(msg, "no such entity") ||
		strings.Contains(msg, "notfound") ||
		strings.Contains(msg, "not found")
}
