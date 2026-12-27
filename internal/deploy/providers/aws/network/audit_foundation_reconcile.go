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

	"lvx-deploy/internal/awsapierr"
	"lvx-deploy/internal/types"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/ec2"
	ec2types "github.com/aws/aws-sdk-go-v2/service/ec2/types"
)

// reconcileFoundationAgainstAWS clears stale journal/state handles and verifies that
// public subnets have an IGW default route via an associated public route table.
// Returns publicReady when staging workers can reach the internet through foundation
// routing, and privateReady when private subnets are associated to private RTs.
func (d *Deployer) reconcileFoundationAgainstAWS(ctx context.Context) (publicReady bool, privateReady bool, err error) {
	ec2Client, err := d.ec2DeleteClient()
	if err != nil {
		return false, false, err
	}

	if d.state.VPCId != "" {
		exists, err := vpcExists(ctx, ec2Client, d.state.VPCId)
		if err != nil {
			return false, false, err
		}
		if !exists {
			d.state.VPCId = ""
		}
	}

	if d.state.VPCId != "" {
		attachedIGW, err := discoverInternetGatewayAttachedToVPC(ctx, ec2Client, d.state.VPCId)
		if err != nil {
			return false, false, err
		}
		if attachedIGW != "" {
			d.state.InternetGatewayId = attachedIGW
			if err := d.applyEC2LvxTags(ctx, ec2Client, attachedIGW, "internet_gateway", nil, networkFoundationIGWName(d.provider.ProjectID())); err != nil {
				return false, false, err
			}
		}
	}

	if d.state.InternetGatewayId != "" {
		attached, err := igwAttachedToVPC(ctx, ec2Client, d.state.InternetGatewayId, d.state.VPCId)
		if err != nil {
			return false, false, err
		}
		if !attached {
			d.state.InternetGatewayId = ""
		}
	}

	d.state.PublicSubnetIds, err = filterExistingSubnetIDs(ctx, ec2Client, d.state.PublicSubnetIds)
	if err != nil {
		return false, false, err
	}
	if len(d.state.PublicSubnetIds) < d.getAZCount() {
		if err := d.mergeTaggedPublicSubnetsFromVPC(ctx, ec2Client); err != nil {
			return false, false, err
		}
	}

	d.state.PrivateSubnetIds, err = filterExistingSubnetIDs(ctx, ec2Client, d.state.PrivateSubnetIds)
	if err != nil {
		return false, false, err
	}
	if len(d.state.PrivateSubnetIds) < d.getAZCount() {
		if err := d.mergeTaggedPrivateSubnetsFromVPC(ctx, ec2Client); err != nil {
			return false, false, err
		}
	}
	d.sanitizeSubnetIDLists()

	var routeTables []ec2types.RouteTable
	if d.state.VPCId != "" {
		out, err := ec2Client.DescribeRouteTables(ctx, &ec2.DescribeRouteTablesInput{
			Filters: []ec2types.Filter{
				{Name: aws.String("vpc-id"), Values: []string{d.state.VPCId}},
			},
		})
		if err != nil {
			return false, false, fmt.Errorf("failed to describe VPC route tables: %w", err)
		}
		routeTables = out.RouteTables
	}

	rtID, ready := reconcilePublicRouteTable(d.state, routeTables)
	d.state.PublicRouteTableId = rtID

	d.state.PrivateRouteTableIds, err = filterExistingRouteTableIDs(ctx, ec2Client, d.state.PrivateRouteTableIds)
	if err != nil {
		return false, false, err
	}

	d.state.NatGatewayIds, err = filterActiveNATGatewayIDs(ctx, ec2Client, d.state.NatGatewayIds)
	if err != nil {
		return false, false, err
	}

	d.state.NatEIPAllocationIds, err = filterExistingEIPAllocationIDs(ctx, ec2Client, d.state.NatEIPAllocationIds)
	if err != nil {
		return false, false, err
	}

	privateReady = privateRoutingAssociationsReady(d.state, routeTables)
	publicReady = ready &&
		d.state.VPCId != "" &&
		d.state.InternetGatewayId != "" &&
		len(d.state.PublicSubnetIds) > 0
	return publicReady, privateReady, nil
}

// privateRoutingAssociationsReady reports whether every private subnet is associated
// to the expected private route table (single NAT: all on RT[0]; per-AZ: index match).
func privateRoutingAssociationsReady(state *NetworkDeploymentState, routeTables []ec2types.RouteTable) bool {
	if state == nil || len(state.PrivateSubnetIds) == 0 || len(state.PrivateRouteTableIds) == 0 {
		return false
	}

	subnetToRT := make(map[string]string)
	for i := range routeTables {
		rt := &routeTables[i]
		rtID := aws.ToString(rt.RouteTableId)
		if rtID == "" {
			continue
		}
		for subnetID := range associatedSubnetIDs(rt.Associations) {
			subnetToRT[subnetID] = rtID
		}
	}

	if len(state.PrivateRouteTableIds) == 1 {
		want := state.PrivateRouteTableIds[0]
		for _, subnetID := range state.PrivateSubnetIds {
			if subnetToRT[subnetID] != want {
				return false
			}
		}
		return true
	}

	for i, subnetID := range state.PrivateSubnetIds {
		if i >= len(state.PrivateRouteTableIds) {
			return false
		}
		if subnetToRT[subnetID] != state.PrivateRouteTableIds[i] {
			return false
		}
	}
	return true
}

type vpcDescribeAPI interface {
	DescribeVpcs(context.Context, *ec2.DescribeVpcsInput, ...func(*ec2.Options)) (*ec2.DescribeVpcsOutput, error)
}
type igwDescribeAPI interface {
	DescribeInternetGateways(context.Context, *ec2.DescribeInternetGatewaysInput, ...func(*ec2.Options)) (*ec2.DescribeInternetGatewaysOutput, error)
}

func vpcExists(ctx context.Context, client vpcDescribeAPI, vpcID string) (bool, error) {
	return singleResourceExists(ctx, vpcID,
		func(ctx context.Context, id string) (bool, error) {
			out, err := client.DescribeVpcs(ctx, &ec2.DescribeVpcsInput{VpcIds: []string{id}})
			if err != nil {
				return false, err
			}
			return len(out.Vpcs) > 0, nil
		},
		func(err error) error {
			return fmt.Errorf("failed to describe VPC %s: %w", vpcID, err)
		},
	)
}

func discoverInternetGatewayAttachedToVPC(ctx context.Context, client igwDescribeAPI, vpcID string) (string, error) {
	if vpcID == "" {
		return "", nil
	}
	out, err := client.DescribeInternetGateways(ctx, &ec2.DescribeInternetGatewaysInput{
		Filters: []ec2types.Filter{
			{Name: aws.String("attachment.vpc-id"), Values: []string{vpcID}},
		},
	})
	if err != nil {
		return "", fmt.Errorf("failed to describe internet gateways for VPC %s: %w", vpcID, err)
	}
	for _, igw := range out.InternetGateways {
		igwID := aws.ToString(igw.InternetGatewayId)
		if igwID == "" {
			continue
		}
		for _, attachment := range igw.Attachments {
			if aws.ToString(attachment.VpcId) == vpcID &&
				internetGatewayAttachmentReady(attachment.State) {
				return igwID, nil
			}
		}
	}
	return "", nil
}

func igwAttachedToVPC(ctx context.Context, client igwDescribeAPI, igwID, vpcID string) (bool, error) {
	if igwID == "" || vpcID == "" {
		return false, nil
	}
	out, err := client.DescribeInternetGateways(ctx, &ec2.DescribeInternetGatewaysInput{
		InternetGatewayIds: []string{igwID},
	})
	if awsapierr.NotFound(err) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("failed to describe internet gateway %s: %w", igwID, err)
	}
	for _, igw := range out.InternetGateways {
		for _, attachment := range igw.Attachments {
			if aws.ToString(attachment.VpcId) == vpcID &&
				internetGatewayAttachmentReady(attachment.State) {
				return true, nil
			}
		}
	}
	return false, nil
}

// Internet gateways report attachment state "available" when attached to a VPC.
// The SDK AttachmentStatus type also defines "attached", so accept either.
func internetGatewayAttachmentReady(state ec2types.AttachmentStatus) bool {
	if state == ec2types.AttachmentStatusAttached {
		return true
	}
	return string(state) == "available"
}

func filterExistingSubnetIDs(ctx context.Context, client EC2DeleteAPI, subnetIDs []string) ([]string, error) {
	return describeExistingIDs(ctx, subnetIDs,
		func(ctx context.Context, ids []string) (map[string]struct{}, error) {
			out, err := client.DescribeSubnets(ctx, &ec2.DescribeSubnetsInput{SubnetIds: ids})
			if err != nil {
				return nil, err
			}
			present := make(map[string]struct{}, len(out.Subnets))
			for _, subnet := range out.Subnets {
				if subnet.SubnetId != nil {
					present[*subnet.SubnetId] = struct{}{}
				}
			}
			return present, nil
		},
		func(err error) error {
			return fmt.Errorf("failed to describe public subnets: %w", err)
		},
	)
}

func filterExistingRouteTableIDs(ctx context.Context, client EC2DeleteAPI, routeTableIDs []string) ([]string, error) {
	return describeExistingIDs(ctx, routeTableIDs,
		func(ctx context.Context, ids []string) (map[string]struct{}, error) {
			out, err := client.DescribeRouteTables(ctx, &ec2.DescribeRouteTablesInput{RouteTableIds: ids})
			if err != nil {
				return nil, err
			}
			present := make(map[string]struct{}, len(out.RouteTables))
			for _, rt := range out.RouteTables {
				if rt.RouteTableId != nil {
					present[*rt.RouteTableId] = struct{}{}
				}
			}
			return present, nil
		},
		func(err error) error {
			return fmt.Errorf("failed to describe route tables: %w", err)
		},
	)
}

func filterActiveNATGatewayIDs(ctx context.Context, client EC2DeleteAPI, natGatewayIDs []string) ([]string, error) {
	if len(natGatewayIDs) == 0 {
		return nil, nil
	}
	out, err := client.DescribeNatGateways(ctx, &ec2.DescribeNatGatewaysInput{
		NatGatewayIds: natGatewayIDs,
	})
	if awsapierr.NotFound(err) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("failed to describe NAT gateways: %w", err)
	}
	remaining := make([]string, 0, len(natGatewayIDs))
	for _, nat := range out.NatGateways {
		if nat.NatGatewayId == nil || nat.State == ec2types.NatGatewayStateDeleted {
			continue
		}
		remaining = append(remaining, *nat.NatGatewayId)
	}
	return remaining, nil
}

func filterExistingEIPAllocationIDs(ctx context.Context, client EC2DeleteAPI, allocationIDs []string) ([]string, error) {
	return describeExistingIDs(ctx, allocationIDs,
		func(ctx context.Context, ids []string) (map[string]struct{}, error) {
			out, err := client.DescribeAddresses(ctx, &ec2.DescribeAddressesInput{AllocationIds: ids})
			if err != nil {
				return nil, err
			}
			present := make(map[string]struct{}, len(out.Addresses))
			for _, addr := range out.Addresses {
				if addr.AllocationId == nil || *addr.AllocationId == "" {
					continue
				}
				present[*addr.AllocationId] = struct{}{}
			}
			return present, nil
		},
		func(err error) error {
			return fmt.Errorf("failed to describe Elastic IPs: %w", err)
		},
	)
}

func reconcilePublicRouteTable(state *NetworkDeploymentState, routeTables []ec2types.RouteTable) (string, bool) {
	if state == nil {
		return "", false
	}
	igwID := state.InternetGatewayId
	subnetIDs := state.PublicSubnetIds
	if igwID == "" || len(subnetIDs) == 0 {
		return "", false
	}

	if state.PublicRouteTableId != "" {
		if rt, ok := findRouteTable(routeTables, state.PublicRouteTableId); ok {
			if publicRouteTableServesSubnets(rt, igwID, subnetIDs) {
				return state.PublicRouteTableId, true
			}
		}
	}

	for i := range routeTables {
		rt := &routeTables[i]
		if rt.RouteTableId == nil {
			continue
		}
		if publicRouteTableServesSubnets(rt, igwID, subnetIDs) {
			return *rt.RouteTableId, true
		}
	}

	return "", false
}

func findRouteTable(routeTables []ec2types.RouteTable, routeTableID string) (*ec2types.RouteTable, bool) {
	for i := range routeTables {
		if aws.ToString(routeTables[i].RouteTableId) == routeTableID {
			return &routeTables[i], true
		}
	}
	return nil, false
}

func publicRouteTableServesSubnets(rt *ec2types.RouteTable, igwID string, subnetIDs []string) bool {
	if rt == nil || igwID == "" || len(subnetIDs) == 0 {
		return false
	}
	if !routeTableHasIGWDefaultRoute(rt.Routes, igwID) {
		return false
	}
	associated := associatedSubnetIDs(rt.Associations)
	for _, subnetID := range subnetIDs {
		if !associated[subnetID] {
			return false
		}
	}
	return true
}

func routeTableHasIGWDefaultRoute(routes []ec2types.Route, igwID string) bool {
	for _, route := range routes {
		if aws.ToString(route.DestinationCidrBlock) != "0.0.0.0/0" {
			continue
		}
		if aws.ToString(route.GatewayId) != igwID {
			continue
		}
		if route.State != ec2types.RouteStateActive && route.State != ec2types.RouteStateBlackhole {
			continue
		}
		return route.State == ec2types.RouteStateActive
	}
	return false
}

func associatedSubnetIDs(associations []ec2types.RouteTableAssociation) map[string]bool {
	associated := make(map[string]bool, len(associations))
	for _, assoc := range associations {
		if assoc.Main != nil && *assoc.Main {
			continue
		}
		if subnetID := aws.ToString(assoc.SubnetId); subnetID != "" {
			associated[subnetID] = true
		}
	}
	return associated
}

func foundationStepsRepairNeeded(readiness map[string]bool) bool {
	for _, key := range types.AWSNetworkFoundationStepOrder {
		if !readiness[key] {
			return true
		}
	}
	return false
}

func (d *Deployer) mergeTaggedPublicSubnetsFromVPC(ctx context.Context, ec2Client EC2DeleteAPI) error {
	return d.mergeTaggedSubnetsFromVPC(ctx, ec2Client, true)
}

func (d *Deployer) mergeTaggedPrivateSubnetsFromVPC(ctx context.Context, ec2Client EC2DeleteAPI) error {
	return d.mergeTaggedSubnetsFromVPC(ctx, ec2Client, false)
}

func (d *Deployer) mergeTaggedSubnetsFromVPC(ctx context.Context, ec2Client EC2DeleteAPI, public bool) error {
	if d.state.VPCId == "" {
		return nil
	}

	filters := append(d.requiredTagFilters(), ec2types.Filter{
		Name:   aws.String("vpc-id"),
		Values: []string{d.state.VPCId},
	})
	out, err := ec2Client.DescribeSubnets(ctx, &ec2.DescribeSubnetsInput{Filters: filters})
	if err != nil {
		return fmt.Errorf("failed to discover tagged subnets in VPC: %w", err)
	}

	for _, subnet := range out.Subnets {
		if subnet.SubnetId == nil {
			continue
		}
		subnetID := *subnet.SubnetId
		if public {
			if isTaggedResourceType(subnet.Tags, "subnet", "public") {
				d.state.PublicSubnetIds = mergeUniqueStrings(d.state.PublicSubnetIds, []string{subnetID})
			}
			continue
		}
		if isTaggedResourceType(subnet.Tags, "subnet", "private") {
			d.state.PrivateSubnetIds = mergeUniqueStrings(d.state.PrivateSubnetIds, []string{subnetID})
		}
	}
	return nil
}
