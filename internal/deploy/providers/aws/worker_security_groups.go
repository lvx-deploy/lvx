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
	"time"

	"lvx-deploy/internal/awsapierr"
	"lvx-deploy/internal/defaults"
	awstags "lvx-deploy/internal/deploy/providers/aws/tags"
	"lvx-deploy/internal/types/state"

	awssdk "github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/ec2"
	ec2types "github.com/aws/aws-sdk-go-v2/service/ec2/types"
)

const (
	workerSGDeleteMaxAttempts = 36
	workerSGDeleteRetryDelay  = 5 * time.Second
)

func projectVPCIDFromState(stateProj *state.Project) string {
	if stateProj == nil || stateProj.Network.AWS == nil {
		return ""
	}
	return strings.TrimSpace(stateProj.Network.AWS.Foundation.VPC.ID)
}

// deleteProjectSecurityGroupsInVPC removes project worker SGs still in the VPC.
// Network and service SGs are deliberately excluded because staging drain runs
// before their owning deployers tear those resources down.
func (p *Provider) deleteProjectSecurityGroupsInVPC(ctx context.Context, region, vpcID, projectID string, explicitIDs []string) error {
	vpcID = strings.TrimSpace(vpcID)
	projectID = strings.TrimSpace(projectID)
	if vpcID == "" || projectID == "" {
		return nil
	}

	ec2Client := ec2.NewFromConfig(p.config, func(opts *ec2.Options) {
		opts.Region = region
	})

	ids, err := discoverProjectSecurityGroupIDsInVPC(ctx, ec2Client, vpcID, projectID, explicitIDs)
	if err != nil {
		return err
	}
	for _, sgID := range ids {
		if err := deleteWorkerSecurityGroupWithRetry(ctx, ec2Client, sgID); err != nil {
			return err
		}
	}
	return nil
}

type ec2DescribeSecurityGroupsAPI interface {
	DescribeSecurityGroups(context.Context, *ec2.DescribeSecurityGroupsInput, ...func(*ec2.Options)) (*ec2.DescribeSecurityGroupsOutput, error)
}

func discoverProjectSecurityGroupIDsInVPC(
	ctx context.Context,
	ec2Client ec2DescribeSecurityGroupsAPI,
	vpcID, projectID string,
	seedIDs []string,
) ([]string, error) {
	out, err := ec2Client.DescribeSecurityGroups(ctx, &ec2.DescribeSecurityGroupsInput{
		Filters: []ec2types.Filter{
			{Name: awssdk.String("vpc-id"), Values: []string{vpcID}},
		},
	})
	if err != nil {
		return nil, fmt.Errorf("describe security groups in vpc %s: %w", vpcID, err)
	}

	seen := make(map[string]struct{}, len(seedIDs)+len(out.SecurityGroups))
	var ids []string
	for _, sgID := range seedIDs {
		sgID = strings.TrimSpace(sgID)
		if sgID == "" {
			continue
		}
		if _, ok := seen[sgID]; ok {
			continue
		}
		seen[sgID] = struct{}{}
		ids = append(ids, sgID)
	}

	for _, sg := range out.SecurityGroups {
		if sg.GroupId == nil {
			continue
		}
		if sg.GroupName != nil && *sg.GroupName == "default" {
			continue
		}
		sgID := *sg.GroupId
		if _, ok := seen[sgID]; ok {
			continue
		}
		tagMap := ec2ResourceTagsToMap(sg.Tags)
		if !isProjectWorkerSecurityGroup(sg, tagMap, projectID) {
			continue
		}
		seen[sgID] = struct{}{}
		ids = append(ids, sgID)
	}

	return ids, nil
}

func isProjectWorkerSecurityGroup(sg ec2types.SecurityGroup, tagMap map[string]string, projectID string) bool {
	if !awstags.BelongsToDeployProject(tagMap, projectID) {
		return false
	}
	if awstags.TagValue(tagMap, "lifecycle") == "ephemeral" {
		return true
	}

	name := strings.TrimSpace(awssdk.ToString(sg.GroupName))
	if name == defaults.ProjectModelStagingWorkerName(projectID) ||
		name == defaults.ProjectImageBuildSharedWorkerName(projectID) {
		return true
	}

	return false
}

func ec2ResourceTagsToMap(tags []ec2types.Tag) map[string]string {
	if len(tags) == 0 {
		return nil
	}
	out := make(map[string]string, len(tags))
	for _, tag := range tags {
		if tag.Key == nil || tag.Value == nil {
			continue
		}
		out[awstags.NormalizeTagKey(*tag.Key)] = *tag.Value
	}
	return out
}

type ec2DeleteSecurityGroupAPI interface {
	DeleteSecurityGroup(context.Context, *ec2.DeleteSecurityGroupInput, ...func(*ec2.Options)) (*ec2.DeleteSecurityGroupOutput, error)
}

func deleteWorkerSecurityGroupWithRetry(ctx context.Context, ec2Client ec2DeleteSecurityGroupAPI, groupID string) error {
	return deleteWorkerSecurityGroupWithRetrySettings(
		ctx,
		ec2Client,
		groupID,
		workerSGDeleteMaxAttempts,
		workerSGDeleteRetryDelay,
	)
}

func deleteWorkerSecurityGroupWithRetrySettings(
	ctx context.Context,
	ec2Client ec2DeleteSecurityGroupAPI,
	groupID string,
	maxAttempts int,
	retryDelay time.Duration,
) error {
	if maxAttempts < 1 {
		maxAttempts = 1
	}
	var lastErr error
	for attempt := 1; attempt <= maxAttempts; attempt++ {
		_, err := ec2Client.DeleteSecurityGroup(ctx, &ec2.DeleteSecurityGroupInput{GroupId: awssdk.String(groupID)})
		if err == nil || awsapierr.HasCode(err, "InvalidGroup.NotFound") {
			return nil
		}
		if !awsapierr.HasCode(err, "DependencyViolation") {
			return fmt.Errorf("failed to delete worker security group %s: %w", groupID, err)
		}
		lastErr = err
		if attempt == maxAttempts {
			break
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("failed to delete worker security group %s: %w", groupID, ctx.Err())
		case <-time.After(retryDelay):
		}
	}
	return fmt.Errorf("failed to delete worker security group %s after waiting for dependencies: %w", groupID, lastErr)
}
