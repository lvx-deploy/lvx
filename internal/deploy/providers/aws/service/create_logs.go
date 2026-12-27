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
	"strings"

	"lvx-deploy/internal/defaults"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/cloudwatchlogs"
	cwtypes "github.com/aws/aws-sdk-go-v2/service/cloudwatchlogs/types"
)

// createServiceLogGroup ensures the per-service CloudWatch log group exists with
// LVX tags and the configured retention policy.
func (d *Deployer) createServiceLogGroup(ctx context.Context) error {
	groupName := d.serviceLogGroupName()
	if groupName == "" {
		return fmt.Errorf("project ID and service ID are required to create the service log group")
	}

	cwClient, err := d.logsClient()
	if err != nil {
		return err
	}

	tags := d.lvxTagMap("log_group", nil)
	_, err = cwClient.CreateLogGroup(ctx, &cloudwatchlogs.CreateLogGroupInput{
		LogGroupName: aws.String(groupName),
		Tags:         tags,
	})
	if err != nil {
		var alreadyExists *cwtypes.ResourceAlreadyExistsException
		if !errors.As(err, &alreadyExists) {
			return fmt.Errorf("failed to create log group %q: %w", groupName, err)
		}
		if tagErr := d.ensureServiceLogGroupTags(ctx, cwClient, groupName, tags); tagErr != nil {
			return tagErr
		}
	}

	_, err = cwClient.PutRetentionPolicy(ctx, &cloudwatchlogs.PutRetentionPolicyInput{
		LogGroupName:    aws.String(groupName),
		RetentionInDays: aws.Int32(defaults.CloudWatchServiceLogRetentionDays),
	})
	if err != nil {
		return fmt.Errorf("failed to set retention on log group %q: %w", groupName, err)
	}

	d.state.LogGroupName = groupName
	return nil
}

func (d *Deployer) ensureServiceLogGroupTags(ctx context.Context, cw LogMutationAPI, groupName string, tags map[string]string) error {
	if len(tags) == 0 {
		return nil
	}
	out, err := cw.DescribeLogGroups(ctx, &cloudwatchlogs.DescribeLogGroupsInput{
		LogGroupNamePrefix: aws.String(groupName),
		Limit:              aws.Int32(5),
	})
	if err != nil {
		return fmt.Errorf("failed to describe log group %q for tagging: %w", groupName, err)
	}
	var arn string
	for _, group := range out.LogGroups {
		if aws.ToString(group.LogGroupName) == groupName {
			arn = aws.ToString(group.Arn)
			break
		}
	}
	if arn == "" {
		return fmt.Errorf("log group %q not found while applying tags", groupName)
	}
	// Log group ARNs from Describe sometimes include a trailing :*; TagResource wants the base ARN.
	arn = strings.TrimSuffix(arn, ":*")
	_, err = cw.TagResource(ctx, &cloudwatchlogs.TagResourceInput{
		ResourceArn: aws.String(arn),
		Tags:        tags,
	})
	if err != nil {
		return fmt.Errorf("failed to tag log group %q: %w", groupName, err)
	}
	return nil
}

func (d *Deployer) serviceLogGroupName() string {
	return defaults.CloudWatchServiceLogGroup(d.provider.ProjectID(), d.service.ID)
}
