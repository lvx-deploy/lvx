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
	"lvx-deploy/internal/awsapierr"

	ec2types "github.com/aws/aws-sdk-go-v2/service/ec2/types"

	"sort"

	"github.com/aws/aws-sdk-go-v2/aws"

	"github.com/aws/aws-sdk-go-v2/service/ec2"

	"context"
	"fmt"

	awstags "lvx-deploy/internal/deploy/providers/aws/tags"
	"strings"
	"time"
)

func (d *Deleter) deleteNatGateway(ctx context.Context, natGatewayID string) error {
	_, err := d.ec2.DeleteNatGateway(ctx, &ec2.DeleteNatGatewayInput{
		NatGatewayId: aws.String(natGatewayID),
	})
	if awsapierr.NotFound(err) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("failed to delete NAT gateway %s: %w", natGatewayID, err)
	}
	return d.waitForNatGatewayDeleted(ctx, natGatewayID)
}

func (d *Deleter) waitForNatGatewayDeleted(ctx context.Context, natGatewayID string) error {
	for i := 0; i < orphanNATMaxAttempts; i++ {
		out, err := d.ec2.DescribeNatGateways(ctx, &ec2.DescribeNatGatewaysInput{
			NatGatewayIds: []string{natGatewayID},
		})
		if err != nil {
			return fmt.Errorf("failed while waiting for NAT gateway %s deletion: %w", natGatewayID, err)
		}
		if len(out.NatGateways) == 0 {
			return nil
		}
		switch out.NatGateways[0].State {
		case ec2types.NatGatewayStateDeleted:
			return nil
		case ec2types.NatGatewayStateFailed:
			return fmt.Errorf("NAT gateway %s failed during deletion", natGatewayID)
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("timed out waiting for NAT gateway %s to be deleted: %w", natGatewayID, ctx.Err())
		case <-time.After(orphanNATPollInterval):
		}
	}
	return fmt.Errorf("timeout waiting for NAT gateway %s to be deleted", natGatewayID)
}

func (d *Deleter) releaseNatEIP(ctx context.Context, allocationID string) error {
	_, err := d.ec2.ReleaseAddress(ctx, &ec2.ReleaseAddressInput{
		AllocationId: aws.String(allocationID),
	})
	if awsapierr.NotFound(err) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("failed to release NAT Elastic IP %s: %w", allocationID, err)
	}
	return nil
}

// waitForSGENIsDetached polls DescribeNetworkInterfaces until no in-use ENIs
// associated with groupID remain, or the context deadline / timeout is reached.
func (d *Deleter) waitForSGENIsDetached(ctx context.Context, groupID string) error {
	deadline := time.Now().Add(orphanSGENITimeout)
	for {
		out, err := d.ec2.DescribeNetworkInterfaces(ctx, &ec2.DescribeNetworkInterfacesInput{
			Filters: []ec2types.Filter{
				{Name: aws.String("group-id"), Values: []string{groupID}},
				{Name: aws.String("status"), Values: []string{"in-use"}},
			},
		})
		if err != nil {
			return fmt.Errorf("describing network interfaces for security group %s: %w", groupID, err)
		}
		if len(out.NetworkInterfaces) == 0 {
			return nil
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("timed out waiting for %d network interface(s) to detach from security group %s", len(out.NetworkInterfaces), groupID)
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("context cancelled while waiting for ENIs to detach from security group %s: %w", groupID, ctx.Err())
		case <-time.After(orphanSGENIPollInterval):
		}
	}
}

func (d *Deleter) deleteSecurityGroup(ctx context.Context, groupID string) error {
	if err := d.waitForSGENIsDetached(ctx, groupID); err != nil {
		return fmt.Errorf("failed to delete security group %s: %w", groupID, err)
	}

	var lastErr error
	for attempt := 1; attempt <= orphanSGMaxAttempts; attempt++ {
		if err := d.removeSGDependencies(ctx, groupID); err != nil {
			return fmt.Errorf("failed to prepare security group %s for deletion: %w", groupID, err)
		}

		_, err := d.ec2.DeleteSecurityGroup(ctx, &ec2.DeleteSecurityGroupInput{GroupId: aws.String(groupID)})
		if awsapierr.NotFound(err) {
			return nil
		}
		if err == nil {
			return nil
		}
		if !awsapierr.DependencyInUse(err) {
			return fmt.Errorf("failed to delete security group %s: %w", groupID, err)
		}

		lastErr = err
		if attempt == orphanSGMaxAttempts {
			break
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("failed to delete security group %s: %w", groupID, ctx.Err())
		case <-time.After(orphanSGRetryDelay):
		}
	}
	if report := d.describeOrphanSGBlockers(ctx, groupID); report != "" {
		return fmt.Errorf("failed to delete security group %s after waiting for dependent resources to detach: %w (remaining dependencies: %s)", groupID, lastErr, report)
	}
	return fmt.Errorf("failed to delete security group %s after waiting for dependent resources to detach: %w", groupID, lastErr)
}

// describeOrphanSGBlockers returns a human-readable summary of what is still blocking
// deletion of the given security group. Called after the retry loop exhausts.
// API errors are silently swallowed - this is a best-effort diagnostic.
func (d *Deleter) describeOrphanSGBlockers(ctx context.Context, groupID string) string {
	parts := make([]string, 0, 3)

	if out, err := d.ec2.DescribeNetworkInterfaces(ctx, &ec2.DescribeNetworkInterfacesInput{
		Filters: []ec2types.Filter{{Name: aws.String("group-id"), Values: []string{groupID}}},
	}); err == nil && len(out.NetworkInterfaces) > 0 {
		ids := make([]string, 0, len(out.NetworkInterfaces))
		for _, ni := range out.NetworkInterfaces {
			if id := aws.ToString(ni.NetworkInterfaceId); id != "" {
				ids = append(ids, id)
			}
		}
		if len(ids) > 0 {
			sort.Strings(ids)
			parts = append(parts, fmt.Sprintf("attached ENIs: %s", strings.Join(ids, ", ")))
		}
	}

	for _, ref := range []struct {
		filter string
		label  string
	}{
		{"ip-permission.group-id", "referenced by ingress rules in SGs"},
		{"egress.ip-permission.group-id", "referenced by egress rules in SGs"},
	} {
		if out, err := d.ec2.DescribeSecurityGroups(ctx, &ec2.DescribeSecurityGroupsInput{
			Filters: []ec2types.Filter{{Name: aws.String(ref.filter), Values: []string{groupID}}},
		}); err == nil && len(out.SecurityGroups) > 0 {
			seen := make(map[string]struct{})
			ids := make([]string, 0, len(out.SecurityGroups))
			for _, sg := range out.SecurityGroups {
				if id := aws.ToString(sg.GroupId); id != "" && id != groupID {
					if _, exists := seen[id]; !exists {
						seen[id] = struct{}{}
						ids = append(ids, id)
					}
				}
			}
			if len(ids) > 0 {
				sort.Strings(ids)
				parts = append(parts, fmt.Sprintf("%s: %s", ref.label, strings.Join(ids, ", ")))
			}
		}
	}

	return strings.Join(parts, "; ")
}

func (d *Deleter) removeSGDependencies(ctx context.Context, groupID string) error {
	if err := d.revokeSelfSGPairPermissions(ctx, groupID, false); err != nil {
		return err
	}
	if err := d.revokeSelfSGPairPermissions(ctx, groupID, true); err != nil {
		return err
	}
	if err := d.revokeManagedRefsToSG(ctx, groupID, false); err != nil {
		return err
	}
	if err := d.revokeManagedRefsToSG(ctx, groupID, true); err != nil {
		return err
	}
	return nil
}

func (d *Deleter) revokeSelfSGPairPermissions(ctx context.Context, groupID string, egress bool) error {
	out, err := d.ec2.DescribeSecurityGroups(ctx, &ec2.DescribeSecurityGroupsInput{GroupIds: []string{groupID}})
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
	permissions = extractOrphanGroupPairPermissions(permissions, "")
	return d.revokeOrphanSGPermissions(ctx, groupID, permissions, egress)
}

func (d *Deleter) revokeManagedRefsToSG(ctx context.Context, targetGroupID string, egress bool) error {
	filterName := "ip-permission.group-id"
	if egress {
		filterName = "egress.ip-permission.group-id"
	}

	out, err := d.ec2.DescribeSecurityGroups(ctx, &ec2.DescribeSecurityGroupsInput{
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
		// Only revoke rules from SGs that are LVX-managed for this project+component,
		// to avoid accidentally modifying customer-owned security groups.
		if !d.isManagedSG(group) {
			continue
		}

		permissions := group.IpPermissions
		if egress {
			permissions = group.IpPermissionsEgress
		}
		permissions = extractOrphanGroupPairPermissions(permissions, targetGroupID)
		if err := d.revokeOrphanSGPermissions(ctx, refGroupID, permissions, egress); err != nil {
			return err
		}
	}
	return nil
}

// isManagedSG reports whether a described security group belongs to this project+component
// and is therefore safe to modify when revoking cross-SG rules.
// When d.componentID is empty (NewAllDeleter - all-component run), any SG in the project
// is considered manageable; otherwise it must match via lvx-deploy:service_id (service SGs)
// or lvx-deploy:network_id (network SGs).
func (d *Deleter) isManagedSG(group ec2types.SecurityGroup) bool {
	tags := toTagMap(group.Tags)
	if !awstags.BelongsToDeployProject(tags, d.projectID) {
		return false
	}
	if d.componentID == "" {
		// All-component run: any LVX-managed SG in this project is fair game.
		return true
	}
	return awstags.TagValue(tags, "service_id") == d.componentID || awstags.TagValue(tags, "network_id") == d.componentID
}

func extractOrphanGroupPairPermissions(permissions []ec2types.IpPermission, referencedGroupID string) []ec2types.IpPermission {
	out := make([]ec2types.IpPermission, 0, len(permissions))
	for _, perm := range permissions {
		pairs := make([]ec2types.UserIdGroupPair, 0, len(perm.UserIdGroupPairs))
		for _, pair := range perm.UserIdGroupPairs {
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
			IpProtocol:       perm.IpProtocol,
			FromPort:         perm.FromPort,
			ToPort:           perm.ToPort,
			UserIdGroupPairs: pairs,
		})
	}
	return out
}

func (d *Deleter) revokeOrphanSGPermissions(ctx context.Context, groupID string, permissions []ec2types.IpPermission, egress bool) error {
	if len(permissions) == 0 {
		return nil
	}
	if egress {
		_, err := d.ec2.RevokeSecurityGroupEgress(ctx, &ec2.RevokeSecurityGroupEgressInput{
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
	_, err := d.ec2.RevokeSecurityGroupIngress(ctx, &ec2.RevokeSecurityGroupIngressInput{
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

func (d *Deleter) deleteRouteTable(ctx context.Context, routeTableID string) error {
	out, err := d.ec2.DescribeRouteTables(ctx, &ec2.DescribeRouteTablesInput{
		RouteTableIds: []string{routeTableID},
	})
	if awsapierr.NotFound(err) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("failed to describe route table %s: %w", routeTableID, err)
	}
	if len(out.RouteTables) == 0 {
		return nil
	}

	for _, assoc := range out.RouteTables[0].Associations {
		if assoc.RouteTableAssociationId == nil {
			continue
		}
		if assoc.Main != nil && *assoc.Main {
			continue
		}
		_, err = d.ec2.DisassociateRouteTable(ctx, &ec2.DisassociateRouteTableInput{
			AssociationId: assoc.RouteTableAssociationId,
		})
		if awsapierr.NotFound(err) {
			continue
		}
		if err != nil {
			return fmt.Errorf("failed to disassociate route table %s: %w", routeTableID, err)
		}
	}

	_, err = d.ec2.DeleteRouteTable(ctx, &ec2.DeleteRouteTableInput{RouteTableId: aws.String(routeTableID)})
	if awsapierr.NotFound(err) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("failed to delete route table %s: %w", routeTableID, err)
	}
	return nil
}

func (d *Deleter) deleteSubnet(ctx context.Context, subnetID string) error {
	_, err := d.ec2.DeleteSubnet(ctx, &ec2.DeleteSubnetInput{SubnetId: aws.String(subnetID)})
	if awsapierr.NotFound(err) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("failed to delete subnet %s: %w", subnetID, err)
	}
	return nil
}

func (d *Deleter) deleteInternetGateway(ctx context.Context, igwID string) error {
	out, err := d.ec2.DescribeInternetGateways(ctx, &ec2.DescribeInternetGatewaysInput{
		InternetGatewayIds: []string{igwID},
	})
	if awsapierr.NotFound(err) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("failed to describe internet gateway %s: %w", igwID, err)
	}
	if len(out.InternetGateways) == 0 {
		return nil
	}

	for _, att := range out.InternetGateways[0].Attachments {
		vpcID := aws.ToString(att.VpcId)
		if vpcID == "" {
			continue
		}
		_, err := d.ec2.DetachInternetGateway(ctx, &ec2.DetachInternetGatewayInput{
			InternetGatewayId: aws.String(igwID),
			VpcId:             aws.String(vpcID),
		})
		if awsapierr.NotFound(err) {
			continue
		}
		if err != nil {
			return fmt.Errorf("failed to detach internet gateway %s from VPC %s: %w", igwID, vpcID, err)
		}
	}

	_, err = d.ec2.DeleteInternetGateway(ctx, &ec2.DeleteInternetGatewayInput{
		InternetGatewayId: aws.String(igwID),
	})
	if awsapierr.NotFound(err) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("failed to delete internet gateway %s: %w", igwID, err)
	}
	return nil
}

func (d *Deleter) deleteVPC(ctx context.Context, vpcID string) error {
	_, err := d.ec2.DeleteVpc(ctx, &ec2.DeleteVpcInput{VpcId: aws.String(vpcID)})
	if awsapierr.NotFound(err) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("failed to delete VPC %s: %w", vpcID, err)
	}
	return nil
}
