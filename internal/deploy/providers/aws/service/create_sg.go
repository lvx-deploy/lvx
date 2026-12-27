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

	"lvx-deploy/internal/defaults"
	awstags "lvx-deploy/internal/deploy/providers/aws/tags"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/ec2"
	ec2types "github.com/aws/aws-sdk-go-v2/service/ec2/types"
)

// serviceSGName returns the canonical security group name for the service.
func serviceSGName(projectID, serviceID string) string {
	return defaults.ServiceAWSResourceName(projectID, serviceID)
}

// sgDescribeAPI is the subset of the EC2 API needed to look up security groups by name.
type sgDescribeAPI interface {
	DescribeSecurityGroups(ctx context.Context, params *ec2.DescribeSecurityGroupsInput, optFns ...func(*ec2.Options)) (*ec2.DescribeSecurityGroupsOutput, error)
}

// resolveServiceSGByName finds a security group ID by name within a VPC.
func resolveServiceSGByName(ctx context.Context, client sgDescribeAPI, vpcID, groupName string) (string, error) {
	out, err := client.DescribeSecurityGroups(ctx, &ec2.DescribeSecurityGroupsInput{
		Filters: []ec2types.Filter{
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

// createServiceSecurityGroup creates the EC2 security group for the service.
//
// Ingress: TCP on the container port from the ALB security group.
// Egress:  All traffic (default AWS behaviour, made explicit).
//
// The operation is idempotent: if the group already exists it is resolved by
// name and d.state.SecurityGroupID is populated without returning an error.
func (d *Deployer) createServiceSecurityGroup(ctx context.Context) error {
	ec2Client, err := d.ec2Client()
	if err != nil {
		return err
	}

	groupName := serviceSGName(d.provider.ProjectID(), d.service.ID)

	result, err := ec2Client.CreateSecurityGroup(ctx, &ec2.CreateSecurityGroupInput{
		GroupName:   aws.String(groupName),
		Description: aws.String(fmt.Sprintf("Security group for service %s", d.service.DisplayName())),
		VpcId:       aws.String(d.state.VpcID),
		TagSpecifications: awstags.EC2TagSpecifications(
			ec2types.ResourceTypeSecurityGroup,
			awstags.WithName(
				d.lvxTagMap("security_group", nil),
				groupName,
			),
		),
	})
	if err != nil {
		if isDuplicateSecurityGroupError(err) {
			existingID, resolveErr := resolveServiceSGByName(ctx, ec2Client, d.state.VpcID, groupName)
			if resolveErr != nil {
				return fmt.Errorf("failed to create service security group (duplicate) and resolve existing: %w", resolveErr)
			}
			d.state.SecurityGroupID = existingID
		} else {
			return fmt.Errorf("failed to create service security group: %w", err)
		}
	} else {
		d.state.SecurityGroupID = aws.ToString(result.GroupId)
	}

	port := d.listenPort()

	// Ingress: allow traffic from the ALB security group on the lvx-auth listen port.
	_, err = ec2Client.AuthorizeSecurityGroupIngress(ctx, &ec2.AuthorizeSecurityGroupIngressInput{
		GroupId: aws.String(d.state.SecurityGroupID),
		IpPermissions: []ec2types.IpPermission{
			{
				IpProtocol: aws.String("tcp"),
				FromPort:   aws.Int32(port),
				ToPort:     aws.Int32(port),
				UserIdGroupPairs: []ec2types.UserIdGroupPair{
					{
						GroupId:     aws.String(d.state.ALBSecurityGroupID),
						Description: aws.String("Allow traffic from ALB"),
					},
				},
			},
		},
	})
	if err != nil && !isDuplicatePermissionError(err) {
		return fmt.Errorf("failed to add service security group ingress rule: %w", err)
	}
	d.state.SGHasListenPortIngress = true

	// Egress: allow all outbound (mirrors the default but makes it explicit).
	_, err = ec2Client.AuthorizeSecurityGroupEgress(ctx, &ec2.AuthorizeSecurityGroupEgressInput{
		GroupId: aws.String(d.state.SecurityGroupID),
		IpPermissions: []ec2types.IpPermission{
			{
				IpProtocol: aws.String("-1"),
				IpRanges: []ec2types.IpRange{
					{
						CidrIp:      aws.String("0.0.0.0/0"),
						Description: aws.String("Allow all outbound"),
					},
				},
			},
		},
	})
	if err != nil && !isDuplicatePermissionError(err) {
		return fmt.Errorf("failed to add service security group egress rule: %w", err)
	}

	return nil
}
