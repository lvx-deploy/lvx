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
	sdk "github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/ec2"
	ec2types "github.com/aws/aws-sdk-go-v2/service/ec2/types"
	"lvx-deploy/internal/awsapierr"
	awstags "lvx-deploy/internal/deploy/providers/aws/tags"
	purgecore "lvx-deploy/internal/purge"
	"strings"
)

type NetworkAPI interface {
	DescribeTags(context.Context, *ec2.DescribeTagsInput, ...func(*ec2.Options)) (*ec2.DescribeTagsOutput, error)
	DescribeInternetGateways(context.Context, *ec2.DescribeInternetGatewaysInput, ...func(*ec2.Options)) (*ec2.DescribeInternetGatewaysOutput, error)
	DescribeRouteTables(context.Context, *ec2.DescribeRouteTablesInput, ...func(*ec2.Options)) (*ec2.DescribeRouteTablesOutput, error)
	DescribeAddresses(context.Context, *ec2.DescribeAddressesInput, ...func(*ec2.Options)) (*ec2.DescribeAddressesOutput, error)
	DescribeSecurityGroups(context.Context, *ec2.DescribeSecurityGroupsInput, ...func(*ec2.Options)) (*ec2.DescribeSecurityGroupsOutput, error)
	RevokeSecurityGroupIngress(context.Context, *ec2.RevokeSecurityGroupIngressInput, ...func(*ec2.Options)) (*ec2.RevokeSecurityGroupIngressOutput, error)
	RevokeSecurityGroupEgress(context.Context, *ec2.RevokeSecurityGroupEgressInput, ...func(*ec2.Options)) (*ec2.RevokeSecurityGroupEgressOutput, error)
	DeleteLaunchTemplate(context.Context, *ec2.DeleteLaunchTemplateInput, ...func(*ec2.Options)) (*ec2.DeleteLaunchTemplateOutput, error)
	DeleteVolume(context.Context, *ec2.DeleteVolumeInput, ...func(*ec2.Options)) (*ec2.DeleteVolumeOutput, error)
	DeleteNetworkInterface(context.Context, *ec2.DeleteNetworkInterfaceInput, ...func(*ec2.Options)) (*ec2.DeleteNetworkInterfaceOutput, error)
	TerminateInstances(context.Context, *ec2.TerminateInstancesInput, ...func(*ec2.Options)) (*ec2.TerminateInstancesOutput, error)
	DeleteNatGateway(context.Context, *ec2.DeleteNatGatewayInput, ...func(*ec2.Options)) (*ec2.DeleteNatGatewayOutput, error)
	ReleaseAddress(context.Context, *ec2.ReleaseAddressInput, ...func(*ec2.Options)) (*ec2.ReleaseAddressOutput, error)
	DeleteSecurityGroup(context.Context, *ec2.DeleteSecurityGroupInput, ...func(*ec2.Options)) (*ec2.DeleteSecurityGroupOutput, error)
	DisassociateRouteTable(context.Context, *ec2.DisassociateRouteTableInput, ...func(*ec2.Options)) (*ec2.DisassociateRouteTableOutput, error)
	DeleteRouteTable(context.Context, *ec2.DeleteRouteTableInput, ...func(*ec2.Options)) (*ec2.DeleteRouteTableOutput, error)
	DeleteSubnet(context.Context, *ec2.DeleteSubnetInput, ...func(*ec2.Options)) (*ec2.DeleteSubnetOutput, error)
	DetachInternetGateway(context.Context, *ec2.DetachInternetGatewayInput, ...func(*ec2.Options)) (*ec2.DetachInternetGatewayOutput, error)
	DeleteInternetGateway(context.Context, *ec2.DeleteInternetGatewayInput, ...func(*ec2.Options)) (*ec2.DeleteInternetGatewayOutput, error)
	DeleteVpc(context.Context, *ec2.DeleteVpcInput, ...func(*ec2.Options)) (*ec2.DeleteVpcOutput, error)
}

func verifyEC2Tags(ctx context.Context, c NetworkAPI, projectID, id, instanceKind string) error {
	tags := map[string]string{}
	var token *string
	for {
		page, err := c.DescribeTags(ctx, &ec2.DescribeTagsInput{Filters: []ec2types.Filter{{Name: sdk.String("resource-id"), Values: []string{id}}}, NextToken: token})
		if err != nil {
			return fmt.Errorf("read EC2 resource tags: %w", err)
		}
		if page == nil {
			return fmt.Errorf("empty EC2 tag response")
		}
		for _, tag := range page.Tags {
			if sdk.ToString(tag.ResourceId) != id {
				return fmt.Errorf("EC2 tag response contains unexpected resource")
			}
			tags[sdk.ToString(tag.Key)] = sdk.ToString(tag.Value)
		}
		if page.NextToken == nil || sdk.ToString(page.NextToken) == "" {
			break
		}
		if sdk.ToString(page.NextToken) == sdk.ToString(token) {
			return fmt.Errorf("invalid EC2 tag pagination")
		}
		token = page.NextToken
	}
	if !awstags.BelongsToDeployProject(tags, projectID) {
		return fmt.Errorf("EC2 resource %s is not tagged as managed by this project", id)
	}
	if instanceKind == "ephemeral_instance" && awstags.TagValue(tags, "lifecycle") != "ephemeral" {
		return fmt.Errorf("EC2 instance %s is not tagged as an ephemeral worker", id)
	}
	if instanceKind == "service_instance" && awstags.TagValue(tags, "component") != "service" {
		return fmt.Errorf("EC2 instance %s is not tagged as a service instance", id)
	}
	return nil
}

// DeleteProjectEC2 verifies target tags and never modifies a dependency unless
// that dependency independently carries the same project ownership tags.
// NAT gateways and instances are asynchronous; the caller must rescan later.
func DeleteProjectEC2(ctx context.Context, c NetworkAPI, scope purgecore.Scope, kind, id string, approved map[string]struct{}) (bool, error) {
	prefixes := map[string]string{"launch_template": "lt-", "volume": "vol-", "network_interface": "eni-", "ephemeral_instance": "i-", "service_instance": "i-", "nat_gateway": "nat-", "nat_eip": "eipalloc-", "security_group": "sg-", "route_table": "rtb-", "subnet": "subnet-", "internet_gateway": "igw-", "vpc": "vpc-"}
	prefix, ok := prefixes[kind]
	if c == nil || scope.AccountID == "" || scope.Region == "" || scope.ProjectID == "" || !ok || !strings.HasPrefix(id, prefix) || len(id) == len(prefix) {
		return false, fmt.Errorf("invalid project EC2 resource")
	}
	if _, ok := approved[id]; !ok {
		return false, fmt.Errorf("EC2 target was not included in the reviewed plan")
	}
	if err := verifyEC2Tags(ctx, c, scope.ProjectID, id, kind); err != nil {
		return false, err
	}
	var err error
	switch kind {
	case "launch_template":
		_, err = c.DeleteLaunchTemplate(ctx, &ec2.DeleteLaunchTemplateInput{LaunchTemplateId: sdk.String(id)})
	case "volume":
		_, err = c.DeleteVolume(ctx, &ec2.DeleteVolumeInput{VolumeId: sdk.String(id)})
	case "network_interface":
		_, err = c.DeleteNetworkInterface(ctx, &ec2.DeleteNetworkInterfaceInput{NetworkInterfaceId: sdk.String(id)})
	case "ephemeral_instance", "service_instance":
		_, err = c.TerminateInstances(ctx, &ec2.TerminateInstancesInput{InstanceIds: []string{id}})
	case "nat_gateway":
		_, err = c.DeleteNatGateway(ctx, &ec2.DeleteNatGatewayInput{NatGatewayId: sdk.String(id)})
	case "nat_eip":
		err = releaseProjectAddress(ctx, c, id)
	case "security_group":
		err = deleteProjectSecurityGroup(ctx, c, scope.ProjectID, id, approved)
	case "subnet":
		_, err = c.DeleteSubnet(ctx, &ec2.DeleteSubnetInput{SubnetId: sdk.String(id)})
	case "vpc":
		_, err = c.DeleteVpc(ctx, &ec2.DeleteVpcInput{VpcId: sdk.String(id)})
	case "internet_gateway":
		err = deleteProjectGateway(ctx, c, scope.ProjectID, id, approved)
	case "route_table":
		err = deleteProjectRouteTable(ctx, c, scope.ProjectID, id, approved)
	}
	if awsapierr.NotFound(err) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("delete project EC2 %s %s: %w", kind, id, err)
	}
	return kind == "nat_gateway" || kind == "ephemeral_instance" || kind == "service_instance", nil
}

func releaseProjectAddress(ctx context.Context, c NetworkAPI, id string) error {
	out, err := c.DescribeAddresses(ctx, &ec2.DescribeAddressesInput{AllocationIds: []string{id}})
	if awsapierr.NotFound(err) {
		return nil
	}
	if err != nil {
		return err
	}
	if out == nil || len(out.Addresses) != 1 || sdk.ToString(out.Addresses[0].AllocationId) != id {
		return fmt.Errorf("cannot verify Elastic IP association")
	}
	address := out.Addresses[0]
	if sdk.ToString(address.AssociationId) != "" || sdk.ToString(address.InstanceId) != "" || sdk.ToString(address.NetworkInterfaceId) != "" {
		return fmt.Errorf("refusing to release an associated Elastic IP")
	}
	_, err = c.ReleaseAddress(ctx, &ec2.ReleaseAddressInput{AllocationId: sdk.String(id)})
	return err
}

func deleteProjectGateway(ctx context.Context, c NetworkAPI, projectID, id string, approved map[string]struct{}) error {
	out, err := c.DescribeInternetGateways(ctx, &ec2.DescribeInternetGatewaysInput{InternetGatewayIds: []string{id}})
	if awsapierr.NotFound(err) {
		return nil
	}
	if err != nil {
		return err
	}
	if out == nil || len(out.InternetGateways) != 1 || sdk.ToString(out.InternetGateways[0].InternetGatewayId) != id {
		return fmt.Errorf("cannot verify internet gateway attachments")
	}
	for _, a := range out.InternetGateways[0].Attachments {
		vpc := sdk.ToString(a.VpcId)
		if vpc == "" {
			return fmt.Errorf("internet gateway has an unidentified attachment")
		}
		if _, ok := approved[vpc]; !ok {
			return fmt.Errorf("internet gateway attachment %s was not included in the reviewed plan", vpc)
		}
		if err := verifyEC2Tags(ctx, c, projectID, vpc, ""); err != nil {
			return err
		}
	}
	for _, a := range out.InternetGateways[0].Attachments {
		_, err = c.DetachInternetGateway(ctx, &ec2.DetachInternetGatewayInput{InternetGatewayId: sdk.String(id), VpcId: a.VpcId})
		if err != nil && !awsapierr.NotFound(err) {
			return err
		}
	}
	_, err = c.DeleteInternetGateway(ctx, &ec2.DeleteInternetGatewayInput{InternetGatewayId: sdk.String(id)})
	return err
}

func deleteProjectRouteTable(ctx context.Context, c NetworkAPI, projectID, id string, approved map[string]struct{}) error {
	out, err := c.DescribeRouteTables(ctx, &ec2.DescribeRouteTablesInput{RouteTableIds: []string{id}})
	if awsapierr.NotFound(err) {
		return nil
	}
	if err != nil {
		return err
	}
	if out == nil || len(out.RouteTables) != 1 || sdk.ToString(out.RouteTables[0].RouteTableId) != id {
		return fmt.Errorf("cannot verify route table associations")
	}
	associations := out.RouteTables[0].Associations
	for _, a := range associations {
		if sdk.ToBool(a.Main) {
			return fmt.Errorf("refusing to delete a main route table")
		}
		dependency := sdk.ToString(a.SubnetId)
		if dependency == "" {
			dependency = sdk.ToString(a.GatewayId)
		}
		if dependency == "" || a.RouteTableAssociationId == nil {
			return fmt.Errorf("route table has an unidentified association")
		}
		if _, ok := approved[dependency]; !ok {
			return fmt.Errorf("route table association %s was not included in the reviewed plan", dependency)
		}
		if err := verifyEC2Tags(ctx, c, projectID, dependency, ""); err != nil {
			return err
		}
	}
	for _, a := range associations {
		_, err = c.DisassociateRouteTable(ctx, &ec2.DisassociateRouteTableInput{AssociationId: a.RouteTableAssociationId})
		if err != nil && !awsapierr.NotFound(err) {
			return err
		}
	}
	_, err = c.DeleteRouteTable(ctx, &ec2.DeleteRouteTableInput{RouteTableId: sdk.String(id)})
	return err
}

type securityGroupReference struct {
	groupID     string
	egress      bool
	permissions []ec2types.IpPermission
}

// deleteProjectSecurityGroup removes only references in independently verified
// project groups. A reference from any foreign group blocks all revocation.
func deleteProjectSecurityGroup(ctx context.Context, c NetworkAPI, projectID, id string, approvedGroups map[string]struct{}) error {
	_, err := c.DeleteSecurityGroup(ctx, &ec2.DeleteSecurityGroupInput{GroupId: sdk.String(id)})
	if err == nil || awsapierr.NotFound(err) {
		return nil
	}
	if !awsapierr.DependencyInUse(err) {
		return err
	}
	target, describeErr := c.DescribeSecurityGroups(ctx, &ec2.DescribeSecurityGroupsInput{GroupIds: []string{id}})
	if describeErr != nil {
		return fmt.Errorf("describe security group dependencies: %w", describeErr)
	}
	if target == nil || len(target.SecurityGroups) != 1 || sdk.ToString(target.SecurityGroups[0].GroupId) != id || sdk.ToString(target.SecurityGroups[0].VpcId) == "" {
		return fmt.Errorf("cannot verify security group VPC")
	}
	vpcID := sdk.ToString(target.SecurityGroups[0].VpcId)
	var token *string
	var refs []securityGroupReference
	for {
		page, e := c.DescribeSecurityGroups(ctx, &ec2.DescribeSecurityGroupsInput{Filters: []ec2types.Filter{{Name: sdk.String("vpc-id"), Values: []string{vpcID}}}, NextToken: token})
		if e != nil {
			return fmt.Errorf("list security group references: %w", e)
		}
		if page == nil {
			return fmt.Errorf("empty security group reference listing")
		}
		for _, group := range page.SecurityGroups {
			groupID := sdk.ToString(group.GroupId)
			if groupID == "" || sdk.ToString(group.VpcId) != vpcID {
				return fmt.Errorf("unexpected security group in VPC listing")
			}
			ingress := permissionsReferencing(group.IpPermissions, id)
			egress := permissionsReferencing(group.IpPermissionsEgress, id)
			if len(ingress) == 0 && len(egress) == 0 {
				continue
			}
			if _, ok := approvedGroups[groupID]; !ok {
				return fmt.Errorf("security group reference %s was not included in the reviewed plan", groupID)
			}
			if e = verifyEC2Tags(ctx, c, projectID, groupID, ""); e != nil {
				return fmt.Errorf("security group reference is not owned by this project: %w", e)
			}
			if len(ingress) > 0 {
				refs = append(refs, securityGroupReference{groupID: groupID, permissions: ingress})
			}
			if len(egress) > 0 {
				refs = append(refs, securityGroupReference{groupID: groupID, egress: true, permissions: egress})
			}
		}
		if page.NextToken == nil || sdk.ToString(page.NextToken) == "" {
			break
		}
		if sdk.ToString(page.NextToken) == sdk.ToString(token) {
			return fmt.Errorf("invalid security group pagination")
		}
		token = page.NextToken
	}
	if len(refs) == 0 {
		return err
	}
	for _, ref := range refs {
		if e := verifyEC2Tags(ctx, c, projectID, ref.groupID, ""); e != nil {
			return e
		}
		if ref.egress {
			_, err = c.RevokeSecurityGroupEgress(ctx, &ec2.RevokeSecurityGroupEgressInput{GroupId: sdk.String(ref.groupID), IpPermissions: ref.permissions})
		} else {
			_, err = c.RevokeSecurityGroupIngress(ctx, &ec2.RevokeSecurityGroupIngressInput{GroupId: sdk.String(ref.groupID), IpPermissions: ref.permissions})
		}
		if err != nil && !awsapierr.PermissionNotFound(err) {
			return fmt.Errorf("revoke project security group reference: %w", err)
		}
	}
	_, err = c.DeleteSecurityGroup(ctx, &ec2.DeleteSecurityGroupInput{GroupId: sdk.String(id)})
	return err
}
func permissionsReferencing(in []ec2types.IpPermission, id string) []ec2types.IpPermission {
	var out []ec2types.IpPermission
	for _, permission := range in {
		var pairs []ec2types.UserIdGroupPair
		for _, pair := range permission.UserIdGroupPairs {
			if sdk.ToString(pair.GroupId) == id {
				pairs = append(pairs, pair)
			}
		}
		if len(pairs) > 0 {
			out = append(out, ec2types.IpPermission{IpProtocol: permission.IpProtocol, FromPort: permission.FromPort, ToPort: permission.ToPort, UserIdGroupPairs: pairs})
		}
	}
	return out
}
