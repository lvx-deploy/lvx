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
	"time"

	awstags "lvx-deploy/internal/deploy/providers/aws/tags"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/ec2"
	"github.com/aws/aws-sdk-go-v2/service/ec2/types"
)

func (d *Deployer) createNATEIP(ctx context.Context) error {
	ec2Client, err := d.ec2EdgeClient()
	if err != nil {
		return err
	}

	want := d.expectedNATGatewayCount()
	for len(d.state.NatEIPAllocationIds) < want {
		index := len(d.state.NatEIPAllocationIds)
		result, err := ec2Client.AllocateAddress(ctx, &ec2.AllocateAddressInput{
			Domain: types.DomainTypeVpc,
			TagSpecifications: awstags.EC2TagSpecifications(
				types.ResourceTypeElasticIp,
				awstags.WithName(
					d.lvxTagMap("nat_eip", map[string]string{"index": fmt.Sprintf("%d", index)}),
					networkEdgeNATEIPName(d.provider.ProjectID(), index),
				),
			),
		})
		if err != nil {
			return fmt.Errorf("failed to allocate NAT Elastic IP %d: %w", index, err)
		}
		if result.AllocationId == nil {
			return fmt.Errorf("no Elastic IP allocation ID returned for index %d", index)
		}
		d.state.NatEIPAllocationIds = append(d.state.NatEIPAllocationIds, *result.AllocationId)
	}
	return nil
}

func (d *Deployer) createNATGateway(ctx context.Context) error {
	want := d.expectedNATGatewayCount()
	if len(d.state.PublicSubnetIds) < want {
		return fmt.Errorf("need %d public subnets for NAT Gateways, have %d", want, len(d.state.PublicSubnetIds))
	}

	ec2Client, err := d.ec2EdgeClient()
	if err != nil {
		return err
	}

	for len(d.state.NatGatewayIds) < want {
		index := len(d.state.NatGatewayIds)
		if index >= len(d.state.NatEIPAllocationIds) {
			return fmt.Errorf("NAT Elastic IP %d is required before creating NAT Gateway", index)
		}

		result, err := ec2Client.CreateNatGateway(ctx, &ec2.CreateNatGatewayInput{
			SubnetId:     aws.String(d.state.PublicSubnetIds[index]),
			AllocationId: aws.String(d.state.NatEIPAllocationIds[index]),
			TagSpecifications: awstags.EC2TagSpecifications(
				types.ResourceTypeNatgateway,
				awstags.WithName(
					d.lvxTagMap("nat_gateway", map[string]string{"index": fmt.Sprintf("%d", index)}),
					networkEdgeNATGatewayName(d.provider.ProjectID(), index),
				),
			),
		})
		if err != nil {
			return fmt.Errorf("failed to create NAT Gateway %d: %w", index, err)
		}
		if result.NatGateway == nil || result.NatGateway.NatGatewayId == nil {
			return fmt.Errorf("no NAT Gateway ID returned for index %d", index)
		}

		natGatewayID := *result.NatGateway.NatGatewayId
		if err := d.waitForNATGatewayAvailable(ctx, natGatewayID); err != nil {
			return err
		}
		d.state.NatGatewayIds = append(d.state.NatGatewayIds, natGatewayID)
	}

	return nil
}

func (d *Deployer) waitForNATGatewayAvailable(ctx context.Context, natGatewayID string) error {
	ec2Client, err := d.ec2EdgeClient()
	if err != nil {
		return err
	}

	const maxAttempts = 30
	for attempt := 0; attempt < maxAttempts; attempt++ {
		out, err := ec2Client.DescribeNatGateways(ctx, &ec2.DescribeNatGatewaysInput{
			NatGatewayIds: []string{natGatewayID},
		})
		if err != nil {
			return fmt.Errorf("failed to describe NAT Gateway %s: %w", natGatewayID, err)
		}
		if len(out.NatGateways) == 0 {
			return fmt.Errorf("NAT Gateway %s not found while waiting for availability", natGatewayID)
		}

		switch out.NatGateways[0].State {
		case types.NatGatewayStateAvailable:
			return nil
		case types.NatGatewayStateFailed:
			return fmt.Errorf("NAT Gateway %s entered failed state", natGatewayID)
		}

		select {
		case <-ctx.Done():
			return fmt.Errorf("timeout waiting for NAT Gateway %s to become available: %w", natGatewayID, ctx.Err())
		case <-time.After(10 * time.Second):
		}
	}

	return fmt.Errorf("timeout waiting for NAT Gateway %s to become available", natGatewayID)
}
