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
	"fmt"
	"sort"
	"strings"

	"lvx-deploy/internal/awsapierr"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/ec2"
	ec2types "github.com/aws/aws-sdk-go-v2/service/ec2/types"
)

func (d *Deployer) removeManagedSecurityGroupDependencies(ctx context.Context, ec2Client EC2DeleteAPI, groupID string) error {
	if groupID == "" {
		return nil
	}

	if err := d.revokeSelfGroupPairPermissions(ctx, ec2Client, groupID, false); err != nil {
		return err
	}
	if err := d.revokeSelfGroupPairPermissions(ctx, ec2Client, groupID, true); err != nil {
		return err
	}
	if err := d.revokeManagedReferencesToGroup(ctx, ec2Client, groupID, false); err != nil {
		return err
	}
	if err := d.revokeManagedReferencesToGroup(ctx, ec2Client, groupID, true); err != nil {
		return err
	}

	return nil
}

func (d *Deployer) revokeSelfGroupPairPermissions(ctx context.Context, ec2Client EC2DeleteAPI, groupID string, egress bool) error {
	out, err := ec2Client.DescribeSecurityGroups(ctx, &ec2.DescribeSecurityGroupsInput{GroupIds: []string{groupID}})
	if awsapierr.NotFound(err) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("failed to describe security group %s: %w", groupID, err)
	}
	if len(out.SecurityGroups) == 0 {
		return nil
	}

	permissions := out.SecurityGroups[0].IpPermissions
	if egress {
		permissions = out.SecurityGroups[0].IpPermissionsEgress
	}

	permissions = extractGroupPairPermissions(permissions, "")
	return d.revokeSecurityGroupPermissions(ctx, ec2Client, groupID, permissions, egress)
}

func (d *Deployer) revokeManagedReferencesToGroup(ctx context.Context, ec2Client EC2DeleteAPI, targetGroupID string, egress bool) error {
	filterName := "ip-permission.group-id"
	if egress {
		filterName = "egress.ip-permission.group-id"
	}

	out, err := ec2Client.DescribeSecurityGroups(ctx, &ec2.DescribeSecurityGroupsInput{
		Filters: []ec2types.Filter{{Name: aws.String(filterName), Values: []string{targetGroupID}}},
	})
	if awsapierr.NotFound(err) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("failed to discover references to security group %s: %w", targetGroupID, err)
	}

	for _, group := range out.SecurityGroups {
		refGroupID := aws.ToString(group.GroupId)
		if refGroupID == "" || refGroupID == targetGroupID {
			continue
		}

		mayRevoke, err := d.mayRevokeSecurityGroupReferences(ctx, refGroupID)
		if err != nil {
			return err
		}
		if !mayRevoke {
			continue
		}

		permissions := group.IpPermissions
		if egress {
			permissions = group.IpPermissionsEgress
		}

		permissions = extractGroupPairPermissions(permissions, targetGroupID)
		if err := d.revokeSecurityGroupPermissions(ctx, ec2Client, refGroupID, permissions, egress); err != nil {
			return err
		}
	}

	return nil
}

func (d *Deployer) mayRevokeSecurityGroupReferences(ctx context.Context, groupID string) (bool, error) {
	tags, exists, err := d.readEC2Tags(ctx, groupID)
	if err != nil {
		return false, err
	}
	if !exists {
		return false, nil
	}

	return securityGroupBelongsToProjectForRevoke(tags, d.provider.ProjectID()), nil
}

func extractGroupPairPermissions(permissions []ec2types.IpPermission, referencedGroupID string) []ec2types.IpPermission {
	out := make([]ec2types.IpPermission, 0, len(permissions))

	for _, permission := range permissions {
		pairs := make([]ec2types.UserIdGroupPair, 0, len(permission.UserIdGroupPairs))
		for _, pair := range permission.UserIdGroupPairs {
			pairGroupID := aws.ToString(pair.GroupId)
			if pairGroupID == "" {
				continue
			}
			if referencedGroupID != "" && pairGroupID != referencedGroupID {
				continue
			}
			pairs = append(pairs, pair)
		}

		if len(pairs) == 0 {
			continue
		}

		out = append(out, ec2types.IpPermission{
			IpProtocol:       permission.IpProtocol,
			FromPort:         permission.FromPort,
			ToPort:           permission.ToPort,
			UserIdGroupPairs: pairs,
		})
	}

	return out
}

func (d *Deployer) revokeSecurityGroupPermissions(ctx context.Context, ec2Client EC2DeleteAPI, groupID string, permissions []ec2types.IpPermission, egress bool) error {
	if len(permissions) == 0 {
		return nil
	}

	if egress {
		_, err := ec2Client.RevokeSecurityGroupEgress(ctx, &ec2.RevokeSecurityGroupEgressInput{
			GroupId:       aws.String(groupID),
			IpPermissions: permissions,
		})
		if awsapierr.PermissionNotFound(err) {
			return nil
		}
		if err != nil {
			return fmt.Errorf("failed to revoke egress references for security group %s: %w", groupID, err)
		}
		return nil
	}

	_, err := ec2Client.RevokeSecurityGroupIngress(ctx, &ec2.RevokeSecurityGroupIngressInput{
		GroupId:       aws.String(groupID),
		IpPermissions: permissions,
	})
	if awsapierr.PermissionNotFound(err) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("failed to revoke ingress references for security group %s: %w", groupID, err)
	}

	return nil
}

func (d *Deployer) securityGroupDependencyReport(ctx context.Context, ec2Client EC2DeleteAPI, groupID string) string {
	if groupID == "" {
		return ""
	}

	parts := make([]string, 0, 3)

	if eniIDs, err := d.securityGroupAttachedENIs(ctx, ec2Client, groupID); err == nil && len(eniIDs) > 0 {
		parts = append(parts, fmt.Sprintf("attached ENIs: %s", strings.Join(eniIDs, ", ")))
	}

	if ingressRefs, err := d.securityGroupReferencingGroups(ctx, ec2Client, groupID, false); err == nil && len(ingressRefs) > 0 {
		parts = append(parts, fmt.Sprintf("referenced by ingress rules in SGs: %s", strings.Join(ingressRefs, ", ")))
	}

	if egressRefs, err := d.securityGroupReferencingGroups(ctx, ec2Client, groupID, true); err == nil && len(egressRefs) > 0 {
		parts = append(parts, fmt.Sprintf("referenced by egress rules in SGs: %s", strings.Join(egressRefs, ", ")))
	}

	return strings.Join(parts, "; ")
}

func (d *Deployer) securityGroupAttachedENIs(ctx context.Context, ec2Client EC2DeleteAPI, groupID string) ([]string, error) {
	out, err := ec2Client.DescribeNetworkInterfaces(ctx, &ec2.DescribeNetworkInterfacesInput{
		Filters: []ec2types.Filter{{Name: aws.String("group-id"), Values: []string{groupID}}},
	})
	if awsapierr.NotFound(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}

	ids := make([]string, 0, len(out.NetworkInterfaces))
	for _, networkInterface := range out.NetworkInterfaces {
		id := aws.ToString(networkInterface.NetworkInterfaceId)
		if id == "" {
			continue
		}
		ids = append(ids, id)
	}

	sort.Strings(ids)
	return ids, nil
}

func (d *Deployer) securityGroupReferencingGroups(ctx context.Context, ec2Client EC2DeleteAPI, targetGroupID string, egress bool) ([]string, error) {
	filterName := "ip-permission.group-id"
	if egress {
		filterName = "egress.ip-permission.group-id"
	}

	out, err := ec2Client.DescribeSecurityGroups(ctx, &ec2.DescribeSecurityGroupsInput{
		Filters: []ec2types.Filter{{Name: aws.String(filterName), Values: []string{targetGroupID}}},
	})
	if awsapierr.NotFound(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}

	seen := make(map[string]struct{}, len(out.SecurityGroups))
	ids := make([]string, 0, len(out.SecurityGroups))
	for _, group := range out.SecurityGroups {
		id := aws.ToString(group.GroupId)
		if id == "" || id == targetGroupID {
			continue
		}
		if _, exists := seen[id]; exists {
			continue
		}
		seen[id] = struct{}{}
		ids = append(ids, id)
	}

	sort.Strings(ids)
	return ids, nil
}
