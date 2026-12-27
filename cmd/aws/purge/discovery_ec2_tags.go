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

	sdk "github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/ec2"
	ec2types "github.com/aws/aws-sdk-go-v2/service/ec2/types"
	"lvx-deploy/internal/awsapierr"
	awstags "lvx-deploy/internal/deploy/providers/aws/tags"
)

type ec2TagReader interface {
	DescribeTags(context.Context, *ec2.DescribeTagsInput, ...func(*ec2.Options)) (*ec2.DescribeTagsOutput, error)
	DescribeInstances(context.Context, *ec2.DescribeInstancesInput, ...func(*ec2.Options)) (*ec2.DescribeInstancesOutput, error)
	DescribeNatGateways(context.Context, *ec2.DescribeNatGatewaysInput, ...func(*ec2.Options)) (*ec2.DescribeNatGatewaysOutput, error)
	DescribeSnapshots(context.Context, *ec2.DescribeSnapshotsInput, ...func(*ec2.Options)) (*ec2.DescribeSnapshotsOutput, error)
}

// ec2TagCandidates discovers all EC2 resources carrying the exact project tag,
// using the LVX Deploy tag namespace. Unknown types remain visible for manual review.
func ec2TagCandidates(ctx context.Context, projectID string, c ec2TagReader) (map[string]struct{}, error) {
	ids := map[string]struct{}{}
	key := awstags.KeyProjectID

	var token *string
	for {
		out, err := c.DescribeTags(ctx, &ec2.DescribeTagsInput{Filters: []ec2types.Filter{{Name: sdk.String("key"), Values: []string{key}}, {Name: sdk.String("value"), Values: []string{projectID}}}, NextToken: token})
		if err != nil {
			return nil, fmt.Errorf("list project EC2 tags: %w", err)
		}
		if out == nil {
			return nil, fmt.Errorf("empty project EC2 tag listing")
		}
		for _, tag := range out.Tags {
			if sdk.ToString(tag.Key) == key && sdk.ToString(tag.Value) == projectID && sdk.ToString(tag.ResourceId) != "" {
				ids[sdk.ToString(tag.ResourceId)] = struct{}{}
			}
		}
		if out.NextToken == nil || sdk.ToString(out.NextToken) == "" {
			break
		}
		if sdk.ToString(out.NextToken) == sdk.ToString(token) {
			return nil, fmt.Errorf("invalid EC2 tag pagination")
		}
		token = out.NextToken
	}

	result := map[string]struct{}{}
	for id := range ids {
		tags := map[string]string{}
		var token *string
		for {
			out, err := c.DescribeTags(ctx, &ec2.DescribeTagsInput{Filters: []ec2types.Filter{{Name: sdk.String("resource-id"), Values: []string{id}}}, NextToken: token})
			if err != nil {
				return nil, fmt.Errorf("read project EC2 tags: %w", err)
			}
			if out == nil {
				return nil, fmt.Errorf("empty EC2 resource tag response")
			}
			for _, tag := range out.Tags {
				if sdk.ToString(tag.ResourceId) != id {
					return nil, fmt.Errorf("unexpected resource in EC2 tag response")
				}
				tags[sdk.ToString(tag.Key)] = sdk.ToString(tag.Value)
			}
			if out.NextToken == nil || sdk.ToString(out.NextToken) == "" {
				break
			}
			if sdk.ToString(out.NextToken) == sdk.ToString(token) {
				return nil, fmt.Errorf("invalid EC2 resource tag pagination")
			}
			token = out.NextToken
		}
		if !awstags.BelongsToDeployProject(tags, projectID) {
			result["unclassified_ec2\t"+id] = struct{}{}
			continue
		}
		kind := ec2CandidateType(id, tags)
		if kind == "snapshot" {
			exists, err := snapshotExists(ctx, c, id)
			if err != nil {
				return nil, err
			}
			if !exists {
				continue
			}
		}
		if strings.HasPrefix(id, "i-") {
			instances, err := c.DescribeInstances(ctx, &ec2.DescribeInstancesInput{InstanceIds: []string{id}})
			if awsapierr.HasCode(err, "InvalidInstanceID.NotFound") {
				continue
			}
			if err != nil {
				return nil, fmt.Errorf("inspect project instance: %w", err)
			}
			if instances == nil || len(instances.Reservations) != 1 || len(instances.Reservations[0].Instances) != 1 || sdk.ToString(instances.Reservations[0].Instances[0].InstanceId) != id {
				return nil, fmt.Errorf("cannot verify project instance state")
			}
			state := instances.Reservations[0].Instances[0].State
			if state == nil {
				return nil, fmt.Errorf("project instance has no state")
			}
			if state.Name == ec2types.InstanceStateNameTerminated {
				continue
			}
		}
		if kind == "nat_gateway" {
			gateways, err := c.DescribeNatGateways(ctx, &ec2.DescribeNatGatewaysInput{NatGatewayIds: []string{id}})
			if awsapierr.HasCode(err, "NatGatewayNotFound") {
				continue
			}
			if err != nil {
				return nil, fmt.Errorf("inspect project NAT gateway: %w", err)
			}
			if gateways == nil || len(gateways.NatGateways) != 1 || sdk.ToString(gateways.NatGateways[0].NatGatewayId) != id {
				return nil, fmt.Errorf("cannot verify project NAT gateway state")
			}
			if gateways.NatGateways[0].State == ec2types.NatGatewayStateDeleted {
				continue
			}
		}
		result[kind+"\t"+id] = struct{}{}
	}
	return result, nil
}
func ec2CandidateType(id string, tags map[string]string) string {
	switch {
	case strings.HasPrefix(id, "vpc-"):
		return "vpc"
	case strings.HasPrefix(id, "subnet-"):
		return "subnet"
	case strings.HasPrefix(id, "rtb-"):
		return "route_table"
	case strings.HasPrefix(id, "igw-"):
		return "internet_gateway"
	case strings.HasPrefix(id, "sg-"):
		return "security_group"
	case strings.HasPrefix(id, "nat-"):
		return "nat_gateway"
	case strings.HasPrefix(id, "eipalloc-"):
		return "nat_eip"
	case strings.HasPrefix(id, "lt-"):
		return "launch_template"
	case strings.HasPrefix(id, "ami-"):
		return "ami"
	case strings.HasPrefix(id, "snap-"):
		return "snapshot"
	case strings.HasPrefix(id, "vol-"):
		return "volume"
	case strings.HasPrefix(id, "eni-"):
		return "network_interface"
	case strings.HasPrefix(id, "i-"):
		if awstags.TagValue(tags, "lifecycle") == "ephemeral" {
			return "ephemeral_instance"
		}
		if awstags.TagValue(tags, "component") == "service" {
			return "service_instance"
		}
		return "unclassified_ec2"
	default:
		return "unclassified_ec2"
	}
}
