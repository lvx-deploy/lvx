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

	"lvx-deploy/internal/deploy/deployment"
)

func (d *Deployer) discoverAndMergeManagedResources(ctx context.Context) error {
	if err := d.discoverAndMergeEC2Resources(ctx); err != nil {
		return err
	}

	if err := d.discoverAndMergeELBResources(ctx); err != nil {
		return err
	}

	return nil
}

func (d *Deployer) hydrateStateFromDeployment(deployment *deployment.NetworkDeployment) {
	if deployment == nil {
		return
	}

	d.state.VPCId = deployment.Resources["vpc_id"]
	d.state.InternetGatewayId = deployment.Resources["internet_gateway_id"]
	d.state.LoadBalancerArn = deployment.Resources["load_balancer_arn"]
	d.state.LoadBalancerName = deployment.Resources["load_balancer_name"]
	d.state.TargetGroupArn = deployment.Resources["target_group_arn"]
	d.state.BaseSGId = deployment.Resources["base_sg_id"]
	d.state.ALBSGId = deployment.Resources["alb_sg_id"]
	d.state.LoadBalancerDNS = deployment.LoadBalancerURL
	d.state.ListenerArn = deployment.ListenerARN
	d.state.ListenerHTTPSArn = deployment.ListenerHTTPSARN
	d.state.WebACLArn = deployment.Resources["web_acl_arn"]
	d.state.PublicRouteTableId = deployment.PublicRouteTableID
	d.state.NatEIPAllocationIds = readIndexedDeploymentIDs(deployment.Resources, "nat_eip_allocation_id")
	d.state.NatGatewayIds = readIndexedDeploymentIDs(deployment.Resources, "nat_gateway_id")
	d.state.PrivateRouteTableIds = readIndexedDeploymentIDs(deployment.Resources, "private_route_table_id")
	d.state.VPCCIDR = deployment.VPCCIDR
	if len(deployment.AvailabilityZones) > 0 {
		d.state.AvailabilityZones = append([]string(nil), deployment.AvailabilityZones...)
	}
	if len(deployment.PublicSubnetIDs) > 0 {
		d.state.PublicSubnetIds = append([]string(nil), deployment.PublicSubnetIDs...)
	}
	if len(deployment.PrivateSubnetIDs) > 0 {
		d.state.PrivateSubnetIds = append([]string(nil), deployment.PrivateSubnetIDs...)
	}
	if len(deployment.PublicSubnetCIDRs) > 0 {
		d.state.PublicSubnetCIDRs = append([]string(nil), deployment.PublicSubnetCIDRs...)
	}
	if len(deployment.PrivateSubnetCIDRs) > 0 {
		d.state.PrivateSubnetCIDRs = append([]string(nil), deployment.PrivateSubnetCIDRs...)
	}
}

func (d *Deployer) hydrateSubnetIDsFromNetworkState() {
	if d == nil || d.state == nil || d.network.State.AWS == nil {
		return
	}
	for _, sub := range d.network.State.AWS.Foundation.Subnets {
		if sub.ID == "" {
			continue
		}
		if sub.Public {
			d.state.PublicSubnetIds = mergeUniqueStrings(d.state.PublicSubnetIds, []string{sub.ID})
			continue
		}
		d.state.PrivateSubnetIds = mergeUniqueStrings(d.state.PrivateSubnetIds, []string{sub.ID})
	}
	d.sanitizeSubnetIDLists()
}
