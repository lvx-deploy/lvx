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

package purge

import (
	"context"
	"fmt"
	"strings"

	"lvx-deploy/internal/awsapierr"
	"lvx-deploy/internal/defaults"
	"lvx-deploy/internal/deploy/providers/aws/pullthrough"
	awstags "lvx-deploy/internal/deploy/providers/aws/tags"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/cloudwatchlogs"
	"github.com/aws/aws-sdk-go-v2/service/ec2"
	ec2types "github.com/aws/aws-sdk-go-v2/service/ec2/types"
	"github.com/aws/aws-sdk-go-v2/service/ecr"
)

type snapshotReader interface {
	DescribeSnapshots(context.Context, *ec2.DescribeSnapshotsInput, ...func(*ec2.Options)) (*ec2.DescribeSnapshotsOutput, error)
}
type logGroupReader interface {
	DescribeLogGroups(context.Context, *cloudwatchlogs.DescribeLogGroupsInput, ...func(*cloudwatchlogs.Options)) (*cloudwatchlogs.DescribeLogGroupsOutput, error)
	ListTagsForResource(context.Context, *cloudwatchlogs.ListTagsForResourceInput, ...func(*cloudwatchlogs.Options)) (*cloudwatchlogs.ListTagsForResourceOutput, error)
}
type cacheRuleReader interface {
	DescribePullThroughCacheRules(context.Context, *ecr.DescribePullThroughCacheRulesInput, ...func(*ecr.Options)) (*ecr.DescribePullThroughCacheRulesOutput, error)
}

// Additional discovery covers resources that ordinary state-based orphan scans omit.
func additionalCandidates(ctx context.Context, projectID string, snapshots snapshotReader, logs logGroupReader, rules cacheRuleReader) (map[string]struct{}, error) {
	found := make(map[string]struct{})
	var next *string
	tagPrefix := awstags.Prefix

	next = nil
	for {
		page, err := snapshots.DescribeSnapshots(ctx, &ec2.DescribeSnapshotsInput{
			OwnerIds: []string{"self"}, NextToken: next,
			Filters: []ec2types.Filter{
				{Name: aws.String("tag:" + tagPrefix + "project_id"), Values: []string{projectID}},
				{Name: aws.String("tag:" + tagPrefix + "managed"), Values: []string{"true"}},
			},
		})
		if err != nil {
			return nil, fmt.Errorf("list project snapshots: %w", err)
		}
		for _, snapshot := range page.Snapshots {
			tags := map[string]string{}
			for _, tag := range snapshot.Tags {
				tags[aws.ToString(tag.Key)] = aws.ToString(tag.Value)
			}
			if awstags.BelongsToDeployProject(tags, projectID) && aws.ToString(snapshot.SnapshotId) != "" {
				id := aws.ToString(snapshot.SnapshotId)
				exists, err := snapshotExists(ctx, snapshots, id)
				if err != nil {
					return nil, err
				}
				if exists {
					found["snapshot\t"+id] = struct{}{}
				}
			}
		}
		if page.NextToken == nil {
			break
		}
		next = page.NextToken
	}

	prefix := "/lvx-deploy/" + projectID + "/"
	next = nil
	for {
		page, err := logs.DescribeLogGroups(ctx, &cloudwatchlogs.DescribeLogGroupsInput{LogGroupNamePrefix: aws.String(prefix), NextToken: next})
		if err != nil {
			return nil, fmt.Errorf("list project log groups: %w", err)
		}
		for _, group := range page.LogGroups {
			name := aws.ToString(group.LogGroupName)
			if strings.HasPrefix(name, prefix) {
				groupARN := aws.ToString(group.LogGroupArn)
				if groupARN == "" {
					groupARN = strings.TrimSuffix(aws.ToString(group.Arn), ":*")
				}
				if groupARN == "" {
					return nil, fmt.Errorf("log group %s missing ARN", name)
				}
				tagged, err := logs.ListTagsForResource(ctx, &cloudwatchlogs.ListTagsForResourceInput{ResourceArn: aws.String(groupARN)})
				if err != nil {
					return nil, fmt.Errorf("read project log group tags: %w", err)
				}
				if tagged == nil {
					return nil, fmt.Errorf("empty log group tag response")
				}
				kind := "log_group"
				project := awstags.TagValue(tagged.Tags, "project_id")
				if awstags.TagValue(tagged.Tags, "managed") != "true" || (project != "" && project != projectID) {
					kind = "unclassified_log_group"
				}
				found[kind+"\t"+name] = struct{}{}
			}
		}
		if page.NextToken == nil {
			break
		}
		next = page.NextToken
	}
	rulePrefix := defaults.RuntimePullThroughCacheRulePrefix(projectID)
	page, err := rules.DescribePullThroughCacheRules(ctx, &ecr.DescribePullThroughCacheRulesInput{EcrRepositoryPrefixes: []string{rulePrefix}})
	if err != nil {
		if pullthrough.IsNotFoundError(err) {
			return found, nil
		}
		return nil, fmt.Errorf("inspect project pull-through cache rule: %w", err)
	}
	for _, rule := range page.PullThroughCacheRules {
		if aws.ToString(rule.EcrRepositoryPrefix) == rulePrefix {
			found["ecr_pull_through_rule\t"+rulePrefix] = struct{}{}
		}
	}
	return found, nil
}

// EC2's tag and filtered snapshot listings can temporarily retain deleted IDs.
func snapshotExists(ctx context.Context, client snapshotReader, id string) (bool, error) {
	out, err := client.DescribeSnapshots(ctx, &ec2.DescribeSnapshotsInput{OwnerIds: []string{"self"}, SnapshotIds: []string{id}})
	if awsapierr.HasCode(err, "InvalidSnapshot.NotFound") {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("verify project snapshot %s: %w", id, err)
	}
	if out == nil || len(out.Snapshots) != 1 || aws.ToString(out.Snapshots[0].SnapshotId) != id {
		return false, fmt.Errorf("cannot verify project snapshot %s", id)
	}
	return true, nil
}
