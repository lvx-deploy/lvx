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

	awstags "lvx-deploy/internal/deploy/providers/aws/tags"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/ec2"
	"github.com/aws/aws-sdk-go-v2/service/ec2/types"
)

func (d *Deployer) createPrivateRouteTable(ctx context.Context) error {
	ec2Client, err := d.ec2EdgeClient()
	if err != nil {
		return err
	}

	want := d.expectedPrivateRouteTableCount()
	for len(d.state.PrivateRouteTableIds) < want {
		index := len(d.state.PrivateRouteTableIds)
		result, err := ec2Client.CreateRouteTable(ctx, &ec2.CreateRouteTableInput{
			VpcId: aws.String(d.state.VPCId),
			TagSpecifications: awstags.EC2TagSpecifications(
				types.ResourceTypeRouteTable,
				awstags.WithName(
					d.lvxTagMap("route_table", map[string]string{"scope": "private", "index": fmt.Sprintf("%d", index)}),
					networkFoundationPrivateRTName(d.provider.ProjectID(), index),
				),
			),
		})
		if err != nil {
			return fmt.Errorf("failed to create private route table %d: %w", index, err)
		}
		if result.RouteTable == nil || result.RouteTable.RouteTableId == nil {
			return fmt.Errorf("no private route table ID returned for index %d", index)
		}
		d.state.PrivateRouteTableIds = append(d.state.PrivateRouteTableIds, *result.RouteTable.RouteTableId)
	}
	return nil
}

func (d *Deployer) attachNATRoutesPrivate(ctx context.Context) error {
	if len(d.state.PrivateRouteTableIds) == 0 {
		return fmt.Errorf("private route tables are required before attaching NAT routes")
	}
	if len(d.state.NatGatewayIds) == 0 {
		return fmt.Errorf("NAT Gateway IDs are required before attaching NAT routes")
	}

	ec2Client, err := d.ec2EdgeClient()
	if err != nil {
		return err
	}

	for i, routeTableID := range d.state.PrivateRouteTableIds {
		natIndex := 0
		if d.isPerAZNAT() {
			natIndex = i
		}
		if natIndex >= len(d.state.NatGatewayIds) {
			return fmt.Errorf("NAT Gateway index %d missing for private route table %s", natIndex, routeTableID)
		}

		_, err = ec2Client.CreateRoute(ctx, &ec2.CreateRouteInput{
			RouteTableId:         aws.String(routeTableID),
			DestinationCidrBlock: aws.String("0.0.0.0/0"),
			NatGatewayId:         aws.String(d.state.NatGatewayIds[natIndex]),
		})
		if err != nil {
			if awsapierr.HasCode(err, "RouteAlreadyExists") {
				continue
			}
			return fmt.Errorf("failed to create private NAT route for route table %s: %w", routeTableID, err)
		}
	}

	return nil
}

func (d *Deployer) associateRoutesPrivate(ctx context.Context) error {
	if len(d.state.PrivateRouteTableIds) == 0 {
		return fmt.Errorf("private route tables are required before associating subnets")
	}
	if len(d.state.PrivateSubnetIds) == 0 {
		return fmt.Errorf("private subnets are required before associating route table")
	}

	ec2Client, err := d.ec2EdgeClient()
	if err != nil {
		return err
	}

	if d.isPerAZNAT() {
		for i, subnetID := range d.state.PrivateSubnetIds {
			if i >= len(d.state.PrivateRouteTableIds) {
				return fmt.Errorf("private route table missing for subnet %s", subnetID)
			}
			if err := d.associateSubnetToRouteTable(ctx, ec2Client, d.state.PrivateRouteTableIds[i], subnetID); err != nil {
				return err
			}
		}
		return nil
	}

	for _, subnetID := range d.state.PrivateSubnetIds {
		if err := d.associateSubnetToRouteTable(ctx, ec2Client, d.state.PrivateRouteTableIds[0], subnetID); err != nil {
			return err
		}
	}
	return nil
}

func (d *Deployer) associateSubnetToRouteTable(ctx context.Context, ec2Client EC2EdgeAPI, routeTableID, subnetID string) error {
	if err := ensureSubnetAssociatedToRouteTable(ctx, ec2Client, routeTableID, subnetID); err != nil {
		return err
	}
	return nil
}
