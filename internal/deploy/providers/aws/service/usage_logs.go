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
	"errors"
	"fmt"

	"lvx-deploy/internal/awsapierr"
	"lvx-deploy/internal/defaults"
	"lvx-deploy/internal/deploy/providers/aws/loggroups"
	"lvx-deploy/internal/types/plan"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/cloudwatchlogs"
	cwtypes "github.com/aws/aws-sdk-go-v2/service/cloudwatchlogs/types"
)

// LogMutationAPI is the CloudWatch Logs surface used for the usage log group and log group deletion.
type LogMutationAPI interface {
	TagResource(context.Context, *cloudwatchlogs.TagResourceInput, ...func(*cloudwatchlogs.Options)) (*cloudwatchlogs.TagResourceOutput, error)
	CreateLogGroup(ctx context.Context, params *cloudwatchlogs.CreateLogGroupInput, optFns ...func(*cloudwatchlogs.Options)) (*cloudwatchlogs.CreateLogGroupOutput, error)
	PutRetentionPolicy(ctx context.Context, params *cloudwatchlogs.PutRetentionPolicyInput, optFns ...func(*cloudwatchlogs.Options)) (*cloudwatchlogs.PutRetentionPolicyOutput, error)
	DescribeLogGroups(ctx context.Context, params *cloudwatchlogs.DescribeLogGroupsInput, optFns ...func(*cloudwatchlogs.Options)) (*cloudwatchlogs.DescribeLogGroupsOutput, error)
	DeleteLogGroup(ctx context.Context, params *cloudwatchlogs.DeleteLogGroupInput, optFns ...func(*cloudwatchlogs.Options)) (*cloudwatchlogs.DeleteLogGroupOutput, error)
}

func (d *Deployer) logsClient() (LogMutationAPI, error) {
	clients, err := d.clientsForRegion()
	if err != nil {
		return nil, err
	}
	if clients.LogMutation == nil {
		return nil, fmt.Errorf("service CloudWatch Logs mutation client is not configured")
	}
	return clients.LogMutation, nil
}

func (d *Deployer) usageLogGroupName() string {
	return defaults.CloudWatchServiceUsageLogGroup(d.provider.ProjectID(), d.service.ID)
}

func (d *Deployer) usageLogging() plan.UsageLogging {
	return plan.EffectiveServiceLogging(d.service.Plan.Logging).Usage
}

// reconcileUsageLogGroup makes the usage log group match the plan. An enabled
// service gets the group created (tagged) with the configured retention. A disabled
// service never creates the group; an existing one is kept until its retention
// expires, and only has its retention aligned. Operational logs are not touched.
func (d *Deployer) reconcileUsageLogGroup(ctx context.Context) error {
	groupName := d.usageLogGroupName()
	if groupName == "" {
		return fmt.Errorf("project ID and service ID are required to reconcile the usage log group")
	}
	usage := d.usageLogging()
	if !usage.IsEnabled() && d.state.UsageLogGroupName == "" {
		return nil
	}

	cwClient, err := d.logsClient()
	if err != nil {
		return err
	}

	if usage.IsEnabled() {
		_, err = cwClient.CreateLogGroup(ctx, &cloudwatchlogs.CreateLogGroupInput{
			LogGroupName: aws.String(groupName),
			Tags:         d.lvxTagMap("usage_log_group", nil),
		})
		if err != nil {
			var exists *cwtypes.ResourceAlreadyExistsException
			if !errors.As(err, &exists) {
				return fmt.Errorf("failed to create usage log group %q: %w", groupName, err)
			}
		}
	}

	days := int32(usage.EffectiveRetentionDays())
	_, err = cwClient.PutRetentionPolicy(ctx, &cloudwatchlogs.PutRetentionPolicyInput{
		LogGroupName:    aws.String(groupName),
		RetentionInDays: aws.Int32(days),
	})
	if err != nil {
		return fmt.Errorf("failed to set retention on usage log group %q: %w", groupName, err)
	}

	d.state.UsageLogGroupName = groupName
	d.state.UsageLogRetentionDays = days
	return nil
}

// discoverUsageLogGroup records whether the usage log group exists and its live
// retention. Always live: retention can only be judged against AWS, not the journal.
func (d *Deployer) discoverUsageLogGroup(ctx context.Context) error {
	groupName := d.usageLogGroupName()
	if groupName == "" {
		return nil
	}
	auditClients, err := d.clientsForRegion()
	if err != nil {
		return err
	}
	out, err := auditClients.Logs.DescribeLogGroups(ctx, &cloudwatchlogs.DescribeLogGroupsInput{
		LogGroupNamePrefix: aws.String(groupName),
		Limit:              aws.Int32(5),
	})
	if err != nil {
		return fmt.Errorf("failed to describe usage log group %q: %w", groupName, err)
	}
	d.state.UsageLogGroupName = ""
	d.state.UsageLogRetentionDays = 0
	for _, group := range out.LogGroups {
		if aws.ToString(group.LogGroupName) == groupName {
			d.state.UsageLogGroupName = groupName
			d.state.UsageLogRetentionDays = aws.ToInt32(group.RetentionInDays)
			break
		}
	}
	return nil
}

// usageLogsOK reports whether the usage log group already matches the plan:
// enabled needs the group with the configured retention; disabled needs no group
// or an existing one whose retention already matches.
func (d *Deployer) usageLogsOK() bool {
	usage := d.usageLogging()
	if d.state.UsageLogGroupName == "" {
		return !usage.IsEnabled()
	}
	return d.state.UsageLogRetentionDays == int32(usage.EffectiveRetentionDays())
}

// deleteUsageLogGroup removes the usage log group; an absent group is not an error.
func (d *Deployer) deleteUsageLogGroup(ctx context.Context) error {
	groupName := d.state.UsageLogGroupName
	if groupName == "" {
		groupName = d.usageLogGroupName()
	}
	if groupName == "" {
		return nil
	}
	cwClient, err := d.logsClient()
	if err != nil {
		return err
	}
	err = loggroups.Delete(ctx, cwClient, groupName)
	if err != nil && !awsapierr.NotFound(err) {
		return fmt.Errorf("failed to delete usage log group %q: %w", groupName, err)
	}
	d.state.UsageLogGroupName = ""
	d.state.UsageLogRetentionDays = 0
	return nil
}
