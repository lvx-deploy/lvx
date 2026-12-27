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
	"strings"

	sdk "github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/aws/arn"
	"github.com/aws/aws-sdk-go-v2/service/cloudwatchlogs"
	"lvx-deploy/internal/awsapierr"
	"lvx-deploy/internal/deploy/providers/aws/loggroups"
	awstags "lvx-deploy/internal/deploy/providers/aws/tags"
	purgecore "lvx-deploy/internal/purge"
)

type LogsAPI interface {
	DescribeLogGroups(context.Context, *cloudwatchlogs.DescribeLogGroupsInput, ...func(*cloudwatchlogs.Options)) (*cloudwatchlogs.DescribeLogGroupsOutput, error)
	ListTagsForResource(context.Context, *cloudwatchlogs.ListTagsForResourceInput, ...func(*cloudwatchlogs.Options)) (*cloudwatchlogs.ListTagsForResourceOutput, error)
	DeleteLogGroup(context.Context, *cloudwatchlogs.DeleteLogGroupInput, ...func(*cloudwatchlogs.Options)) (*cloudwatchlogs.DeleteLogGroupOutput, error)
}

// DeleteProjectLogGroup accepts only an exact project-namespaced group with
// managed tags. Some worker groups have no project tag, so their exact path
// and managed tag jointly establish ownership.
func DeleteProjectLogGroup(ctx context.Context, client LogsAPI, scope purgecore.Scope, name string) error {
	if client == nil || scope.AccountID == "" || scope.Region == "" || scope.ProjectID == "" {
		return fmt.Errorf("verified logs scope and client are required")
	}
	prefix := "/lvx-deploy/" + scope.ProjectID + "/"
	if !strings.HasPrefix(name, prefix) || len(name) == len(prefix) {
		return fmt.Errorf("log group is outside the project namespace")
	}
	var marker *string
	var groupARN string
	groupFound := false
	for {
		page, err := client.DescribeLogGroups(ctx, &cloudwatchlogs.DescribeLogGroupsInput{LogGroupNamePrefix: sdk.String(name), NextToken: marker})
		if err != nil {
			return fmt.Errorf("describe project log group: %w", err)
		}
		if page == nil {
			return fmt.Errorf("cannot verify project log group")
		}
		for _, g := range page.LogGroups {
			if sdk.ToString(g.LogGroupName) == name {
				groupFound = true
				groupARN = sdk.ToString(g.LogGroupArn)
				if groupARN == "" {
					groupARN = strings.TrimSuffix(sdk.ToString(g.Arn), ":*")
				}
				break
			}
		}
		if groupFound || page.NextToken == nil {
			break
		}
		if sdk.ToString(page.NextToken) == sdk.ToString(marker) {
			return fmt.Errorf("repeated log group pagination token")
		}
		marker = page.NextToken
	}
	if groupARN == "" {
		if groupFound {
			return fmt.Errorf("cannot verify project log group ARN")
		}
		return nil
	}
	parsed, err := arn.Parse(groupARN)
	if err != nil || parsed.Service != "logs" || parsed.Region != scope.Region || parsed.AccountID != scope.AccountID || parsed.Resource != "log-group:"+name {
		return fmt.Errorf("log group does not match the reviewed AWS scope")
	}
	tagged, err := client.ListTagsForResource(ctx, &cloudwatchlogs.ListTagsForResourceInput{ResourceArn: sdk.String(groupARN)})
	if awsapierr.HasCode(err, "ResourceNotFoundException") {
		return nil
	}
	if err != nil {
		return fmt.Errorf("read project log group tags: %w", err)
	}
	if tagged == nil || awstags.TagValue(tagged.Tags, "managed") != "true" {
		return fmt.Errorf("log group is not tagged as managed by LVX Deploy")
	}
	project := awstags.TagValue(tagged.Tags, "project_id")
	if project != "" && project != scope.ProjectID {
		return fmt.Errorf("log group is tagged for another project")
	}
	err = loggroups.Delete(ctx, client, name)
	if awsapierr.HasCode(err, "ResourceNotFoundException") {
		return nil
	}
	if err != nil {
		return fmt.Errorf("delete project log group: %w", err)
	}
	return nil
}
