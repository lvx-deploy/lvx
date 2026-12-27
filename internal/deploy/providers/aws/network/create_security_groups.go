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
	"strings"

	awstags "lvx-deploy/internal/deploy/providers/aws/tags"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/ec2"
	"github.com/aws/aws-sdk-go-v2/service/ec2/types"
	"github.com/aws/smithy-go"
)

// createSecurityGroups creates security groups for the ALB and service instances.
func (d *Deployer) createSecurityGroups(ctx context.Context) error {
	// Create ALB security group first (for public access)
	if err := d.createALBSecurityGroup(ctx); err != nil {
		return err
	}

	// Create base security group (allows traffic from ALB to service instances).
	if err := d.createBaseSecurityGroup(ctx); err != nil {
		return err
	}

	return nil
}

// createALBSecurityGroup creates a security group for the Application Load Balancer.
func (d *Deployer) createALBSecurityGroup(ctx context.Context) error {
	ec2Client, err := d.ec2EdgeClient()
	if err != nil {
		return err
	}
	groupName := networkEdgeALBSGName(d.provider.ProjectID())

	// Create security group
	result, err := ec2Client.CreateSecurityGroup(ctx, &ec2.CreateSecurityGroupInput{
		GroupName:   aws.String(groupName),
		Description: aws.String("Security group for network edge load balancer"),
		VpcId:       aws.String(d.state.VPCId),
		TagSpecifications: awstags.EC2TagSpecifications(
			types.ResourceTypeSecurityGroup,
			awstags.WithName(
				d.lvxTagMap("security_group", nil),
				groupName,
			),
		),
	})
	if err != nil {
		if isDuplicateSecurityGroupError(err) {
			existingID, resolveErr := resolveSecurityGroupIDByName(ctx, ec2Client, d.state.VPCId, groupName)
			if resolveErr != nil {
				return fmt.Errorf("failed to create ALB security group (duplicate name) and resolve existing group: %w", resolveErr)
			}
			d.state.ALBSGId = existingID
			if tagErr := d.applyEC2LvxTags(ctx, ec2Client, existingID, "security_group", nil, groupName); tagErr != nil {
				return tagErr
			}
		} else {
			return fmt.Errorf("failed to create ALB security group: %w", err)
		}
	} else {
		d.state.ALBSGId = *result.GroupId
	}

	// Add ingress rules for HTTP (80) and HTTPS (443)
	if d.isPublicExposure() {
		// Allow HTTP from anywhere
		_, err = ec2Client.AuthorizeSecurityGroupIngress(ctx, &ec2.AuthorizeSecurityGroupIngressInput{
			GroupId: aws.String(d.state.ALBSGId),
			IpPermissions: []types.IpPermission{
				{
					IpProtocol: aws.String("tcp"),
					FromPort:   aws.Int32(80),
					ToPort:     aws.Int32(80),
					IpRanges: []types.IpRange{
						{
							CidrIp:      aws.String("0.0.0.0/0"),
							Description: aws.String("Allow HTTP from anywhere"),
						},
					},
				},
				{
					IpProtocol: aws.String("tcp"),
					FromPort:   aws.Int32(443),
					ToPort:     aws.Int32(443),
					IpRanges: []types.IpRange{
						{
							CidrIp:      aws.String("0.0.0.0/0"),
							Description: aws.String("Allow HTTPS from anywhere"),
						},
					},
				},
			},
		})
		if err != nil && !isDuplicatePermissionError(err) {
			return fmt.Errorf("failed to add ALB ingress rules: %w", err)
		}
	}

	// Add egress rule (allow all outbound)
	_, err = ec2Client.AuthorizeSecurityGroupEgress(ctx, &ec2.AuthorizeSecurityGroupEgressInput{
		GroupId: aws.String(d.state.ALBSGId),
		IpPermissions: []types.IpPermission{
			{
				IpProtocol: aws.String("-1"), // All protocols
				IpRanges: []types.IpRange{
					{
						CidrIp:      aws.String("0.0.0.0/0"),
						Description: aws.String("Allow all outbound"),
					},
				},
			},
		},
	})
	if err != nil && !isDuplicatePermissionError(err) {
		return fmt.Errorf("failed to add ALB egress rules: %w", err)
	}

	return nil
}

// createBaseSecurityGroup creates a security group for service instances behind the ALB.
func (d *Deployer) createBaseSecurityGroup(ctx context.Context) error {
	ec2Client, err := d.ec2EdgeClient()
	if err != nil {
		return err
	}
	groupName := networkEdgeBaseSGName(d.provider.ProjectID())

	// Create security group
	result, err := ec2Client.CreateSecurityGroup(ctx, &ec2.CreateSecurityGroupInput{
		GroupName:   aws.String(groupName),
		Description: aws.String("Security group for network edge service instances"),
		VpcId:       aws.String(d.state.VPCId),
		TagSpecifications: awstags.EC2TagSpecifications(
			types.ResourceTypeSecurityGroup,
			awstags.WithName(
				d.lvxTagMap("security_group", nil),
				groupName,
			),
		),
	})
	if err != nil {
		if isDuplicateSecurityGroupError(err) {
			existingID, resolveErr := resolveSecurityGroupIDByName(ctx, ec2Client, d.state.VPCId, groupName)
			if resolveErr != nil {
				return fmt.Errorf("failed to create base security group (duplicate name) and resolve existing group: %w", resolveErr)
			}
			d.state.BaseSGId = existingID
			if tagErr := d.applyEC2LvxTags(ctx, ec2Client, existingID, "security_group", nil, groupName); tagErr != nil {
				return tagErr
			}
		} else {
			return fmt.Errorf("failed to create base security group: %w", err)
		}
	} else {
		d.state.BaseSGId = *result.GroupId
	}

	// Add ingress rule: Allow traffic from ALB security group on all ports
	// (Services will specify their own ports, so we allow all for flexibility)
	_, err = ec2Client.AuthorizeSecurityGroupIngress(ctx, &ec2.AuthorizeSecurityGroupIngressInput{
		GroupId: aws.String(d.state.BaseSGId),
		IpPermissions: []types.IpPermission{
			{
				IpProtocol: aws.String("tcp"),
				FromPort:   aws.Int32(0),
				ToPort:     aws.Int32(65535),
				UserIdGroupPairs: []types.UserIdGroupPair{
					{
						GroupId:     aws.String(d.state.ALBSGId),
						Description: aws.String("Allow traffic from ALB"),
					},
				},
			},
		},
	})
	if err != nil && !isDuplicatePermissionError(err) {
		return fmt.Errorf("failed to add target ingress rules: %w", err)
	}

	// Add egress rule (allow all outbound)
	_, err = ec2Client.AuthorizeSecurityGroupEgress(ctx, &ec2.AuthorizeSecurityGroupEgressInput{
		GroupId: aws.String(d.state.BaseSGId),
		IpPermissions: []types.IpPermission{
			{
				IpProtocol: aws.String("-1"), // All protocols
				IpRanges: []types.IpRange{
					{
						CidrIp:      aws.String("0.0.0.0/0"),
						Description: aws.String("Allow all outbound"),
					},
				},
			},
		},
	})
	if err != nil && !isDuplicatePermissionError(err) {
		return fmt.Errorf("failed to add target egress rules: %w", err)
	}

	return nil
}

func isDuplicatePermissionError(err error) bool {
	if err == nil {
		return false
	}

	var apiErr smithy.APIError
	if errors.As(err, &apiErr) {
		if strings.EqualFold(apiErr.ErrorCode(), "InvalidPermission.Duplicate") {
			return true
		}
	}

	return strings.Contains(strings.ToLower(err.Error()), "invalidpermission.duplicate")
}

func isDuplicateSecurityGroupError(err error) bool {
	if err == nil {
		return false
	}

	var apiErr smithy.APIError
	if errors.As(err, &apiErr) {
		if strings.EqualFold(apiErr.ErrorCode(), "InvalidGroup.Duplicate") {
			return true
		}
	}

	return strings.Contains(strings.ToLower(err.Error()), "invalidgroup.duplicate")
}

func resolveSecurityGroupIDByName(ctx context.Context, ec2Client EC2EdgeAPI, vpcID string, groupName string) (string, error) {
	out, err := ec2Client.DescribeSecurityGroups(ctx, &ec2.DescribeSecurityGroupsInput{
		Filters: []types.Filter{
			{Name: aws.String("vpc-id"), Values: []string{vpcID}},
			{Name: aws.String("group-name"), Values: []string{groupName}},
		},
	})
	if err != nil {
		return "", fmt.Errorf("failed to describe existing security group %q in vpc %q: %w", groupName, vpcID, err)
	}

	if len(out.SecurityGroups) == 0 || out.SecurityGroups[0].GroupId == nil || *out.SecurityGroups[0].GroupId == "" {
		return "", fmt.Errorf("existing security group %q in vpc %q not found", groupName, vpcID)
	}

	return *out.SecurityGroups[0].GroupId, nil
}
