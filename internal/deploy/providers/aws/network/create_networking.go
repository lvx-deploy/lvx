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
	"net"

	awstags "lvx-deploy/internal/deploy/providers/aws/tags"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/ec2"
	"github.com/aws/aws-sdk-go-v2/service/ec2/types"
)

// createInternetGateway creates and attaches an Internet Gateway to the VPC.
func (d *Deployer) createInternetGateway(ctx context.Context) error {
	ec2Client, err := d.ec2FoundationClient()
	if err != nil {
		return err
	}

	igwName := networkFoundationIGWName(d.provider.ProjectID())

	if d.state.VPCId != "" {
		if d.state.InternetGatewayId != "" {
			attached, attachErr := igwAttachedToVPC(ctx, ec2Client, d.state.InternetGatewayId, d.state.VPCId)
			if attachErr != nil {
				return attachErr
			}
			if attached {
				return d.applyEC2LvxTags(ctx, ec2Client, d.state.InternetGatewayId, "internet_gateway", nil, igwName)
			}
		}
		attachedIGW, attachErr := discoverInternetGatewayAttachedToVPC(ctx, ec2Client, d.state.VPCId)
		if attachErr != nil {
			return attachErr
		}
		if attachedIGW != "" {
			d.state.InternetGatewayId = attachedIGW
			return d.applyEC2LvxTags(ctx, ec2Client, attachedIGW, "internet_gateway", nil, igwName)
		}
	}

	// Create Internet Gateway
	result, err := ec2Client.CreateInternetGateway(ctx, &ec2.CreateInternetGatewayInput{
		TagSpecifications: awstags.EC2TagSpecifications(
			types.ResourceTypeInternetGateway,
			awstags.WithName(
				d.lvxTagMap("internet_gateway", nil),
				igwName,
			),
		),
	})
	if err != nil {
		return fmt.Errorf("failed to create internet gateway: %w", err)
	}

	d.state.InternetGatewayId = *result.InternetGateway.InternetGatewayId

	// Attach to VPC
	_, err = ec2Client.AttachInternetGateway(ctx, &ec2.AttachInternetGatewayInput{
		InternetGatewayId: aws.String(d.state.InternetGatewayId),
		VpcId:             aws.String(d.state.VPCId),
	})
	if err != nil {
		return fmt.Errorf("failed to attach internet gateway: %w", err)
	}

	return nil
}

// createSubnets creates public and private subnets across multiple availability zones.
func (d *Deployer) createSubnets(ctx context.Context) error {
	ec2Client, err := d.ec2FoundationClient()
	if err != nil {
		return err
	}

	if err := d.discoverAndMergeEC2Resources(ctx); err != nil {
		return err
	}

	// Get available AZs
	azCount := d.getAZCount()
	azs, err := d.getAvailabilityZones(ctx, azCount)
	if err != nil {
		return err
	}
	d.state.AvailabilityZones = append([]string(nil), azs...)

	publicCIDRs, privateCIDRs, err := subnetCIDRsForVPC(d.getVPCCIDR(), len(azs))
	if err != nil {
		return fmt.Errorf("failed to instance subnet CIDRs: %w", err)
	}

	d.state.PublicSubnetIds = d.state.PublicSubnetIds[:0]
	d.state.PublicSubnetCIDRs = d.state.PublicSubnetCIDRs[:0]
	d.state.PrivateSubnetIds = d.state.PrivateSubnetIds[:0]
	d.state.PrivateSubnetCIDRs = d.state.PrivateSubnetCIDRs[:0]

	// Create public subnets (one per AZ)
	for i, az := range azs {
		cidr := publicCIDRs[i]
		subnetID, err := d.ensureSubnet(ctx, ec2Client, az, cidr, "public", i)
		if err != nil {
			return err
		}
		d.state.PublicSubnetIds = append(d.state.PublicSubnetIds, subnetID)
		d.state.PublicSubnetCIDRs = append(d.state.PublicSubnetCIDRs, cidr)
	}

	// Create private subnets (one per AZ)
	for i, az := range azs {
		cidr := privateCIDRs[i]
		subnetID, err := d.ensureSubnet(ctx, ec2Client, az, cidr, "private", i)
		if err != nil {
			return err
		}
		d.state.PrivateSubnetIds = append(d.state.PrivateSubnetIds, subnetID)
		d.state.PrivateSubnetCIDRs = append(d.state.PrivateSubnetCIDRs, cidr)
	}

	return nil
}

func (d *Deployer) ensureSubnet(ctx context.Context, ec2Client EC2FoundationAPI, az, cidr, subnetType string, index int) (string, error) {
	subnetID, err := findSubnetIDByCIDR(ctx, ec2Client, d.state.VPCId, cidr)
	if err != nil {
		return "", err
	}
	if subnetID != "" {
		name := networkFoundationSubnetName(d.provider.ProjectID(), subnetType, index)
		linked := map[string]string{"scope": subnetType, "index": fmt.Sprintf("%d", index)}
		if err := d.applyEC2LvxTags(ctx, ec2Client, subnetID, "subnet", linked, name); err != nil {
			return "", err
		}
		if subnetType == "public" {
			if err := d.ensurePublicSubnetAutoAssignIP(ctx, ec2Client, subnetID); err != nil {
				return "", err
			}
		}
		return subnetID, nil
	}
	return d.createSubnet(ctx, ec2Client, az, cidr, subnetType, index)
}

func findSubnetIDByCIDR(ctx context.Context, ec2Client EC2FoundationAPI, vpcID, cidr string) (string, error) {
	if vpcID == "" || cidr == "" {
		return "", nil
	}
	out, err := ec2Client.DescribeSubnets(ctx, &ec2.DescribeSubnetsInput{
		Filters: []types.Filter{
			{Name: aws.String("vpc-id"), Values: []string{vpcID}},
			{Name: aws.String("cidr-block"), Values: []string{cidr}},
		},
	})
	if err != nil {
		return "", fmt.Errorf("failed to describe subnet for CIDR %s: %w", cidr, err)
	}
	if len(out.Subnets) == 0 || out.Subnets[0].SubnetId == nil {
		return "", nil
	}
	return *out.Subnets[0].SubnetId, nil
}

func (d *Deployer) ensurePublicSubnetAutoAssignIP(ctx context.Context, ec2Client EC2FoundationAPI, subnetID string) error {
	_, err := ec2Client.ModifySubnetAttribute(ctx, &ec2.ModifySubnetAttributeInput{
		SubnetId:            aws.String(subnetID),
		MapPublicIpOnLaunch: &types.AttributeBooleanValue{Value: aws.Bool(true)},
	})
	if err != nil {
		return fmt.Errorf("failed to enable auto-assign public IP: %w", err)
	}
	return nil
}

// subnetCIDRsForVPC derives public and private subnet CIDRs from a VPC CIDR.
// For a /16 VPC the public subnets occupy the lower half (offsets 0, /20 each)
// and private subnets occupy the upper half (offset halfway, /20 each), matching
// the standard AWS layout. Supports up to 8 AZs without overlap (AWS max is 6).
func subnetCIDRsForVPC(vpcCIDR string, azCount int) (public, private []string, err error) {
	_, vpcNet, err := net.ParseCIDR(vpcCIDR)
	if err != nil {
		return nil, nil, fmt.Errorf("invalid VPC CIDR %q: %w", vpcCIDR, err)
	}
	baseIP := vpcNet.IP.To4()
	if baseIP == nil {
		return nil, nil, fmt.Errorf("VPC CIDR must be IPv4")
	}
	ones, _ := vpcNet.Mask.Size()
	subnetOnes := ones + 4 // each subnet is 1/16 of the VPC (e.g. /20 for a /16)
	subnetSize := uint32(1) << uint(32-subnetOnes)
	halfSize := uint32(1) << uint(32-ones-1) // half the VPC address space

	base := uint32(baseIP[0])<<24 | uint32(baseIP[1])<<16 | uint32(baseIP[2])<<8 | uint32(baseIP[3])

	for i := 0; i < azCount; i++ {
		pubBase := base + uint32(i)*subnetSize
		public = append(public, cidrFromUint32(pubBase, subnetOnes))
		privBase := base + halfSize + uint32(i)*subnetSize
		private = append(private, cidrFromUint32(privBase, subnetOnes))
	}
	return public, private, nil
}

func cidrFromUint32(ip uint32, ones int) string {
	return fmt.Sprintf("%d.%d.%d.%d/%d",
		ip>>24, (ip>>16)&0xff, (ip>>8)&0xff, ip&0xff, ones)
}

// getAvailabilityZones retrieves available AZs in the target region.
func (d *Deployer) getAvailabilityZones(ctx context.Context, count int) ([]string, error) {
	ec2Client, err := d.ec2FoundationClient()
	if err != nil {
		return nil, err
	}

	result, err := ec2Client.DescribeAvailabilityZones(ctx, &ec2.DescribeAvailabilityZonesInput{
		Filters: []types.Filter{
			{
				Name:   aws.String("region-name"),
				Values: []string{d.provider.Region()},
			},
			{
				Name:   aws.String("state"),
				Values: []string{"available"},
			},
		},
	})
	if err != nil {
		return nil, fmt.Errorf("failed to describe availability zones: %w", err)
	}

	var azs []string
	for i := 0; i < count && i < len(result.AvailabilityZones); i++ {
		azs = append(azs, *result.AvailabilityZones[i].ZoneName)
	}

	if len(azs) < count {
		return nil, fmt.Errorf("insufficient availability zones: need %d, found %d", count, len(azs))
	}

	return azs, nil
}

// createSubnet creates a single subnet.
func (d *Deployer) createSubnet(ctx context.Context, ec2Client EC2FoundationAPI, az, cidr, subnetType string, index int) (string, error) {
	result, err := ec2Client.CreateSubnet(ctx, &ec2.CreateSubnetInput{
		VpcId:            aws.String(d.state.VPCId),
		CidrBlock:        aws.String(cidr),
		AvailabilityZone: aws.String(az),
		TagSpecifications: awstags.EC2TagSpecifications(
			types.ResourceTypeSubnet,
			awstags.WithName(
				d.lvxTagMap("subnet", map[string]string{
					"scope": subnetType,
					"index": fmt.Sprintf("%d", index),
				}),
				networkFoundationSubnetName(d.provider.ProjectID(), subnetType, index),
			),
		),
	})
	if err != nil {
		return "", fmt.Errorf("failed to create %s subnet: %w", subnetType, err)
	}

	subnetId := *result.Subnet.SubnetId

	if subnetType == "public" {
		if err := d.ensurePublicSubnetAutoAssignIP(ctx, ec2Client, subnetId); err != nil {
			return "", err
		}
	}

	return subnetId, nil
}

// configureRouteTables creates and configures route tables for the subnets.
func (d *Deployer) configureRouteTables(ctx context.Context) error {
	ec2Client, err := d.ec2FoundationClient()
	if err != nil {
		return err
	}

	out, err := ec2Client.DescribeRouteTables(ctx, &ec2.DescribeRouteTablesInput{
		Filters: []types.Filter{
			{Name: aws.String("vpc-id"), Values: []string{d.state.VPCId}},
		},
	})
	if err != nil {
		return fmt.Errorf("failed to describe VPC route tables: %w", err)
	}

	publicRTName := networkFoundationPublicRTName(d.provider.ProjectID())
	rtID, ready := findOrAdoptPublicRouteTable(d.state, out.RouteTables)
	created := false
	if rtID == "" {
		rtResult, err := ec2Client.CreateRouteTable(ctx, &ec2.CreateRouteTableInput{
			VpcId: aws.String(d.state.VPCId),
			TagSpecifications: awstags.EC2TagSpecifications(
				types.ResourceTypeRouteTable,
				awstags.WithName(
					d.lvxTagMap("route_table", map[string]string{"scope": "public"}),
					publicRTName,
				),
			),
		})
		if err != nil {
			return fmt.Errorf("failed to create route table: %w", err)
		}
		rtID = *rtResult.RouteTable.RouteTableId
		created = true
	}

	d.state.PublicRouteTableId = rtID
	if !created {
		if err := d.applyEC2LvxTags(ctx, ec2Client, rtID, "route_table", map[string]string{"scope": "public"}, publicRTName); err != nil {
			return err
		}
	}
	if ready {
		return nil
	}

	if err := ensureIGWDefaultRoute(ctx, ec2Client, rtID, d.state.InternetGatewayId); err != nil {
		return err
	}

	d.sanitizeSubnetIDLists()
	for _, subnetID := range d.state.PublicSubnetIds {
		if err := ensureSubnetAssociatedToRouteTable(ctx, ec2Client, rtID, subnetID); err != nil {
			return fmt.Errorf("failed to associate route table with subnet: %w", err)
		}
	}

	return nil
}
