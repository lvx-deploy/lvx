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

package network

import (
	"context"
	"errors"
	"fmt"
	"lvx-deploy/internal/awsapierr"
	"strings"

	awstags "lvx-deploy/internal/deploy/providers/aws/tags"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/ec2"
	ec2types "github.com/aws/aws-sdk-go-v2/service/ec2/types"
	"github.com/aws/aws-sdk-go-v2/service/elasticloadbalancingv2"
	"github.com/aws/aws-sdk-go-v2/service/s3"
)

var errBackfillTargetNotFound = errors.New("ec2 resource not found during safety-tag backfill")

func (d *Deployer) ensureEC2ResourceManaged(ctx context.Context, resourceID string, resourceType string) (bool, error) {
	tags, exists, err := d.readEC2Tags(ctx, resourceID)
	if err != nil {
		return false, err
	}
	if !exists {
		return false, nil
	}

	if hasRequiredDeleteTags(tags, d.provider.ProjectID(), d.provider.ProjectID()) {
		return true, nil
	}

	// Backfill missing safety tags when the resource ID is
	// explicitly tracked by this target's deployment state.
	if err := d.backfillEC2SafetyTags(ctx, resourceID); err != nil {
		if errors.Is(err, errBackfillTargetNotFound) {
			return false, nil
		}
		return false, err
	}

	tags, exists, err = d.readEC2Tags(ctx, resourceID)
	if err != nil {
		return false, err
	}
	if !exists {
		return false, nil
	}

	if !hasRequiredDeleteTags(tags, d.provider.ProjectID(), d.provider.ProjectID()) {
		return false, fmt.Errorf("refusing to delete %s %s: missing required lvx-deploy:* safety tags", resourceType, resourceID)
	}

	return true, nil
}

func (d *Deployer) backfillEC2SafetyTags(ctx context.Context, resourceID string) error {
	resourceKind, shouldBackfill := d.stateBackfillResourceKind(resourceID)
	if !shouldBackfill {
		return nil
	}

	ec2Client, err := d.ec2DeleteClient()
	if err != nil {
		return err
	}

	err = d.applyEC2LvxTags(ctx, ec2Client, resourceID, resourceKind, nil, "")
	if isEC2TaggingTargetNotFound(err) {
		return errBackfillTargetNotFound
	}
	if err != nil {
		return err
	}

	return nil
}

func (d *Deployer) stateBackfillResourceKind(resourceID string) (string, bool) {
	if resourceID == "" || d.state == nil {
		return "", false
	}

	if resourceID == d.state.VPCId {
		return "vpc", true
	}

	if resourceID == d.state.InternetGatewayId || containsResourceID(d.state.ManagedInternetGatewayIds, resourceID) {
		return "internet_gateway", true
	}

	if resourceID == d.state.PublicRouteTableId {
		return "route_table", true
	}

	if containsResourceID(d.state.PrivateRouteTableIds, resourceID) {
		return "route_table", true
	}

	if containsResourceID(d.state.NatGatewayIds, resourceID) {
		return "nat_gateway", true
	}

	if containsResourceID(d.state.NatEIPAllocationIds, resourceID) {
		return "nat_eip", true
	}

	if resourceID == d.state.BaseSGId || resourceID == d.state.ALBSGId {
		return "security_group", true
	}

	if containsResourceID(d.state.ManagedSecurityGroupIds, resourceID) {
		return "security_group", true
	}

	if containsResourceID(d.state.PublicSubnetIds, resourceID) || containsResourceID(d.state.PrivateSubnetIds, resourceID) {
		return "subnet", true
	}

	return "", false
}

func containsResourceID(values []string, target string) bool {
	for _, value := range values {
		if value == target {
			return true
		}
	}

	return false
}

func isEC2TaggingTargetNotFound(err error) bool {
	if err == nil {
		return false
	}

	if awsapierr.HasCode(err, "InvalidGroup.NotFound") ||
		awsapierr.HasCode(err, "InvalidSubnetID.NotFound") ||
		awsapierr.HasCode(err, "InvalidRouteTableID.NotFound") ||
		awsapierr.HasCode(err, "InvalidVpcID.NotFound") ||
		awsapierr.HasCode(err, "InvalidInternetGatewayID.NotFound") {
		return true
	}

	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "does not exist") || strings.Contains(msg, "not found")
}

func (d *Deployer) ensureELBResourceManaged(ctx context.Context, resourceARN string, resourceType string) (bool, error) {
	tags, exists, err := d.readELBTags(ctx, resourceARN)
	if err != nil {
		return false, err
	}
	if !exists {
		return false, nil
	}

	if !hasRequiredDeleteTags(tags, d.provider.ProjectID(), d.provider.ProjectID()) {
		return false, fmt.Errorf("refusing to delete %s %s: missing required lvx-deploy:* safety tags", resourceType, resourceARN)
	}

	return true, nil
}

func (d *Deployer) ensureS3BucketManaged(ctx context.Context, bucketName string) (bool, error) {
	tags, exists, err := d.readS3BucketTags(ctx, bucketName)
	if err != nil {
		return false, err
	}
	if !exists {
		return false, nil
	}

	if !hasRequiredDeleteTags(tags, d.provider.ProjectID(), d.provider.ProjectID()) {
		return false, fmt.Errorf("refusing to delete staging bucket %s: missing required lvx-deploy:* safety tags", bucketName)
	}

	return true, nil
}

func (d *Deployer) readEC2Tags(ctx context.Context, resourceID string) (map[string]string, bool, error) {
	ec2Client, err := d.ec2DeleteClient()
	if err != nil {
		return nil, false, err
	}
	out, err := ec2Client.DescribeTags(ctx, &ec2.DescribeTagsInput{
		Filters: []ec2types.Filter{
			{Name: aws.String("resource-id"), Values: []string{resourceID}},
		},
	})
	if awsapierr.NotFound(err) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, fmt.Errorf("failed reading tags for %s: %w", resourceID, err)
	}

	tags := map[string]string{}
	for _, t := range out.Tags {
		if t.Key == nil || t.Value == nil {
			continue
		}
		tags[*t.Key] = *t.Value
	}

	if len(tags) == 0 {
		return nil, true, nil
	}

	return tags, true, nil
}

func (d *Deployer) readELBTags(ctx context.Context, resourceARN string) (map[string]string, bool, error) {
	elbv2Client, err := d.elbv2DeleteClient()
	if err != nil {
		return nil, false, err
	}
	out, err := elbv2Client.DescribeTags(ctx, &elasticloadbalancingv2.DescribeTagsInput{ResourceArns: []string{resourceARN}})
	if awsapierr.NotFound(err) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, fmt.Errorf("failed reading tags for %s: %w", resourceARN, err)
	}
	if len(out.TagDescriptions) == 0 {
		return nil, true, nil
	}

	tags := map[string]string{}
	for _, t := range out.TagDescriptions[0].Tags {
		if t.Key == nil || t.Value == nil {
			continue
		}
		tags[*t.Key] = *t.Value
	}

	if len(tags) == 0 {
		return nil, true, nil
	}

	return tags, true, nil
}

func (d *Deployer) readS3BucketTags(ctx context.Context, bucketName string) (map[string]string, bool, error) {
	s3Client, err := d.s3DeleteClient()
	if err != nil {
		return nil, false, err
	}

	out, err := s3Client.GetBucketTagging(ctx, &s3.GetBucketTaggingInput{Bucket: aws.String(bucketName)})
	if awsapierr.HasCode(err, "NoSuchBucket") {
		return nil, false, nil
	}
	if awsapierr.HasCode(err, "NoSuchTagSet") {
		return map[string]string{}, true, nil
	}
	if err != nil {
		return nil, false, fmt.Errorf("failed reading tags for %s: %w", bucketName, err)
	}

	tags := map[string]string{}
	for _, t := range out.TagSet {
		if t.Key == nil || t.Value == nil {
			continue
		}
		tags[*t.Key] = *t.Value
	}

	return tags, true, nil
}

func hasRequiredDeleteTags(tags map[string]string, projectID string, _ string) bool {
	if len(tags) == 0 {
		return false
	}

	if !awstags.BelongsToDeployProject(tags, projectID) {
		return false
	}
	switch awstags.TagValue(tags, "component") {
	case "network", "project":
		return true
	default:
		return false
	}
}

// securityGroupBelongsToProjectForRevoke reports whether ingress/egress on this SG may be
// revoked while deleting network edge groups (includes service SGs that reference the ALB SG).
func securityGroupBelongsToProjectForRevoke(tags map[string]string, projectID string) bool {
	if len(tags) == 0 {
		return false
	}
	if !awstags.BelongsToDeployProject(tags, projectID) {
		return false
	}
	switch awstags.TagValue(tags, "component") {
	case "network", "project", "service":
		return true
	default:
		return false
	}
}
