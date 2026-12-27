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

	awstags "lvx-deploy/internal/deploy/providers/aws/tags"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/ec2"
	"github.com/aws/aws-sdk-go-v2/service/ec2/types"
)

// createVPC creates a VPC for the network foundation.
func (d *Deployer) createVPC(ctx context.Context) error {
	vpcName := networkFoundationVPCName(d.provider.ProjectID())

	if d.state.VPCId != "" {
		ec2Client, err := d.ec2FoundationClient()
		if err != nil {
			return err
		}
		exists, err := vpcExists(ctx, ec2Client, d.state.VPCId)
		if err != nil {
			return err
		}
		if exists {
			if d.state.VPCCIDR == "" {
				d.state.VPCCIDR = d.getVPCCIDR()
			}
			if err := d.applyEC2LvxTags(ctx, ec2Client, d.state.VPCId, "vpc", nil, vpcName); err != nil {
				return err
			}
			return d.enableVPCDNS(ctx)
		}
		d.state.VPCId = ""
	}

	if err := d.discoverAndMergeEC2Resources(ctx); err != nil {
		return err
	}
	if d.state.VPCId != "" {
		if d.state.VPCCIDR == "" {
			d.state.VPCCIDR = d.getVPCCIDR()
		}
		ec2Client, err := d.ec2FoundationClient()
		if err != nil {
			return err
		}
		if err := d.applyEC2LvxTags(ctx, ec2Client, d.state.VPCId, "vpc", nil, vpcName); err != nil {
			return err
		}
		return d.enableVPCDNS(ctx)
	}

	ec2Client, err := d.ec2FoundationClient()
	if err != nil {
		return err
	}
	vpcCIDR := d.getVPCCIDR()

	input := &ec2.CreateVpcInput{
		CidrBlock: aws.String(vpcCIDR),
		TagSpecifications: awstags.EC2TagSpecifications(
			types.ResourceTypeVpc,
			awstags.WithName(
				d.lvxTagMap("vpc", nil),
				vpcName,
			),
		),
	}

	result, err := ec2Client.CreateVpc(ctx, input)
	if err != nil {
		return fmt.Errorf("failed to create VPC: %w", err)
	}

	d.state.VPCId = *result.Vpc.VpcId
	d.state.VPCCIDR = vpcCIDR

	// Enable DNS hostnames and resolution
	if err := d.enableVPCDNS(ctx); err != nil {
		return err
	}

	return nil
}

// enableVPCDNS enables DNS hostnames and DNS resolution for the VPC.
func (d *Deployer) enableVPCDNS(ctx context.Context) error {
	ec2Client, err := d.ec2FoundationClient()
	if err != nil {
		return err
	}

	// Enable DNS hostnames
	_, err = ec2Client.ModifyVpcAttribute(ctx, &ec2.ModifyVpcAttributeInput{
		VpcId:              aws.String(d.state.VPCId),
		EnableDnsHostnames: &types.AttributeBooleanValue{Value: aws.Bool(true)},
	})
	if err != nil {
		return fmt.Errorf("failed to enable DNS hostnames: %w", err)
	}

	// Enable DNS support
	_, err = ec2Client.ModifyVpcAttribute(ctx, &ec2.ModifyVpcAttributeInput{
		VpcId:            aws.String(d.state.VPCId),
		EnableDnsSupport: &types.AttributeBooleanValue{Value: aws.Bool(true)},
	})
	if err != nil {
		return fmt.Errorf("failed to enable DNS support: %w", err)
	}

	return nil
}
