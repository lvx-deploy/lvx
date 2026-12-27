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
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/ec2"
	"github.com/aws/aws-sdk-go-v2/service/ec2/types"
)

func (d *Deployer) reconcileNATTopology(ctx context.Context) error {
	if err := d.deletePrivateRouteTableAssociations(ctx); err != nil {
		return err
	}
	if err := d.deleteNATGateways(ctx); err != nil {
		return err
	}
	if err := d.releaseNATEIPs(ctx); err != nil {
		return err
	}
	if err := d.deletePrivateRouteTables(ctx); err != nil {
		return err
	}
	d.state.NatEIPAllocationIds = nil
	d.state.NatGatewayIds = nil
	d.state.PrivateRouteTableIds = nil
	return nil
}

func (d *Deployer) deletePrivateRouteTableAssociations(ctx context.Context) error {
	ec2Client, err := d.ec2DeleteClient()
	if err != nil {
		return err
	}

	for _, routeTableID := range d.state.PrivateRouteTableIds {
		if routeTableID == "" {
			continue
		}
		exists, err := d.ensureEC2ResourceManaged(ctx, routeTableID, "private route table")
		if err != nil || !exists {
			if err != nil {
				return err
			}
			continue
		}

		describeResult, err := ec2Client.DescribeRouteTables(ctx, &ec2.DescribeRouteTablesInput{
			RouteTableIds: []string{routeTableID},
		})
		if awsapierr.NotFound(err) {
			continue
		}
		if err != nil {
			return fmt.Errorf("failed to describe private route table %s: %w", routeTableID, err)
		}
		if len(describeResult.RouteTables) == 0 {
			continue
		}

		for _, assoc := range describeResult.RouteTables[0].Associations {
			if assoc.RouteTableAssociationId == nil || assoc.Main != nil && *assoc.Main {
				continue
			}
			_, err = ec2Client.DisassociateRouteTable(ctx, &ec2.DisassociateRouteTableInput{
				AssociationId: assoc.RouteTableAssociationId,
			})
			if awsapierr.NotFound(err) {
				continue
			}
			if err != nil {
				return fmt.Errorf("failed to disassociate private route table %s: %w", routeTableID, err)
			}
		}
	}
	return nil
}

func (d *Deployer) deleteNATGateways(ctx context.Context) error {
	ec2Client, err := d.ec2DeleteClient()
	if err != nil {
		return err
	}

	for _, natGatewayID := range d.state.NatGatewayIds {
		if natGatewayID == "" {
			continue
		}
		exists, err := d.ensureEC2ResourceManaged(ctx, natGatewayID, "NAT Gateway")
		if err != nil || !exists {
			if err != nil {
				return err
			}
			continue
		}

		_, err = ec2Client.DeleteNatGateway(ctx, &ec2.DeleteNatGatewayInput{
			NatGatewayId: aws.String(natGatewayID),
		})
		if awsapierr.NotFound(err) {
			continue
		}
		if err != nil {
			return fmt.Errorf("failed to delete NAT Gateway %s: %w", natGatewayID, err)
		}
		if err := d.waitForNATGatewayDeleted(ctx, natGatewayID); err != nil {
			return err
		}
	}
	return nil
}

func (d *Deployer) waitForNATGatewayDeleted(ctx context.Context, natGatewayID string) error {
	ec2Client, err := d.ec2DeleteClient()
	if err != nil {
		return err
	}

	const maxAttempts = 30
	for attempt := 0; attempt < maxAttempts; attempt++ {
		out, err := ec2Client.DescribeNatGateways(ctx, &ec2.DescribeNatGatewaysInput{
			NatGatewayIds: []string{natGatewayID},
		})
		if err != nil {
			return fmt.Errorf("failed to describe NAT Gateway %s during deletion wait: %w", natGatewayID, err)
		}
		if len(out.NatGateways) == 0 {
			return nil
		}

		switch out.NatGateways[0].State {
		case types.NatGatewayStateDeleted:
			return nil
		case types.NatGatewayStateDeleting:
		case types.NatGatewayStateFailed:
			return fmt.Errorf("NAT Gateway %s failed during deletion", natGatewayID)
		}

		select {
		case <-ctx.Done():
			return fmt.Errorf("timeout waiting for NAT Gateway %s deletion: %w", natGatewayID, ctx.Err())
		case <-time.After(10 * time.Second):
		}
	}

	return fmt.Errorf("timeout waiting for NAT Gateway %s deletion", natGatewayID)
}

func (d *Deployer) releaseNATEIPs(ctx context.Context) error {
	ec2Client, err := d.ec2DeleteClient()
	if err != nil {
		return err
	}

	for _, allocationID := range d.state.NatEIPAllocationIds {
		if allocationID == "" {
			continue
		}
		_, err = ec2Client.ReleaseAddress(ctx, &ec2.ReleaseAddressInput{
			AllocationId: aws.String(allocationID),
		})
		if awsapierr.NotFound(err) {
			continue
		}
		if err != nil {
			return fmt.Errorf("failed to release NAT Elastic IP %s: %w", allocationID, err)
		}
	}
	return nil
}

func (d *Deployer) deletePrivateRouteTables(ctx context.Context) error {
	ec2Client, err := d.ec2DeleteClient()
	if err != nil {
		return err
	}

	for _, routeTableID := range d.state.PrivateRouteTableIds {
		if routeTableID == "" {
			continue
		}
		exists, err := d.ensureEC2ResourceManaged(ctx, routeTableID, "private route table")
		if err != nil || !exists {
			if err != nil {
				return err
			}
			continue
		}

		_, err = ec2Client.DeleteRouteTable(ctx, &ec2.DeleteRouteTableInput{
			RouteTableId: aws.String(routeTableID),
		})
		if awsapierr.NotFound(err) {
			continue
		}
		if err != nil {
			return fmt.Errorf("failed to delete private route table %s: %w", routeTableID, err)
		}
	}
	return nil
}

// deleteNATGateway satisfies edge delete step key.
func (d *Deployer) deleteNATGateway(ctx context.Context) error {
	return d.deleteNATGateways(ctx)
}

// releaseNATEIP satisfies edge delete step key.
func (d *Deployer) releaseNATEIP(ctx context.Context) error {
	return d.releaseNATEIPs(ctx)
}

// deletePrivateRouteTable satisfies edge delete step key.
func (d *Deployer) deletePrivateRouteTable(ctx context.Context) error {
	return d.deletePrivateRouteTables(ctx)
}
