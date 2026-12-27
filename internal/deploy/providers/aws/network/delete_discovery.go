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
	"strings"

	awstags "lvx-deploy/internal/deploy/providers/aws/tags"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/ec2"
	ec2types "github.com/aws/aws-sdk-go-v2/service/ec2/types"
	"github.com/aws/aws-sdk-go-v2/service/elasticloadbalancingv2"
	elbtypes "github.com/aws/aws-sdk-go-v2/service/elasticloadbalancingv2/types"
)

func (d *Deployer) discoverAndMergeEC2Resources(ctx context.Context) error {
	ec2Client, err := d.ec2DeleteClient()
	if err != nil {
		return err
	}
	filters := d.requiredTagFilters()

	if d.state.VPCId == "" {
		out, err := ec2Client.DescribeVpcs(ctx, &ec2.DescribeVpcsInput{Filters: filters})
		if err != nil {
			return fmt.Errorf("failed to discover tagged VPCs: %w", err)
		}
		if len(out.Vpcs) > 0 && out.Vpcs[0].VpcId != nil {
			d.state.VPCId = *out.Vpcs[0].VpcId
		}
	}

	if err := d.discoverManagedInternetGateways(ctx); err != nil {
		return err
	}

	subnetsOut, err := ec2Client.DescribeSubnets(ctx, &ec2.DescribeSubnetsInput{Filters: filters})
	if err != nil {
		return fmt.Errorf("failed to discover tagged subnets: %w", err)
	}

	for _, subnet := range subnetsOut.Subnets {
		if subnet.SubnetId == nil {
			continue
		}

		subnetID := *subnet.SubnetId
		if isTaggedResourceType(subnet.Tags, "subnet", "public") {
			d.state.PublicSubnetIds = mergeUniqueStrings(d.state.PublicSubnetIds, []string{subnetID})
			continue
		}

		if isTaggedResourceType(subnet.Tags, "subnet", "private") {
			d.state.PrivateSubnetIds = mergeUniqueStrings(d.state.PrivateSubnetIds, []string{subnetID})
			continue
		}

		d.state.PrivateSubnetIds = mergeUniqueStrings(d.state.PrivateSubnetIds, []string{subnetID})
	}
	d.sanitizeSubnetIDLists()

	routeTablesOut, err := ec2Client.DescribeRouteTables(ctx, &ec2.DescribeRouteTablesInput{Filters: filters})
	if err != nil {
		return fmt.Errorf("failed to discover tagged route tables: %w", err)
	}
	if d.state.PublicRouteTableId == "" {
		for _, rt := range routeTablesOut.RouteTables {
			if rt.RouteTableId == nil {
				continue
			}
			if isTaggedResourceType(rt.Tags, "route_table", "public") {
				d.state.PublicRouteTableId = *rt.RouteTableId
				break
			}
		}
		if d.state.PublicRouteTableId == "" && len(routeTablesOut.RouteTables) > 0 && routeTablesOut.RouteTables[0].RouteTableId != nil {
			d.state.PublicRouteTableId = *routeTablesOut.RouteTables[0].RouteTableId
		}
	}

	d.state.PrivateRouteTableIds = mergeUniqueStrings(d.state.PrivateRouteTableIds, discoverTaggedPrivateRouteTables(routeTablesOut.RouteTables))

	addressesOut, err := ec2Client.DescribeAddresses(ctx, &ec2.DescribeAddressesInput{Filters: filters})
	if err != nil {
		return fmt.Errorf("failed to discover tagged Elastic IPs: %w", err)
	}
	for _, addr := range addressesOut.Addresses {
		if addr.AllocationId == nil {
			continue
		}
		if isTaggedResourceType(addr.Tags, "nat_eip", "") {
			d.state.NatEIPAllocationIds = mergeUniqueStrings(d.state.NatEIPAllocationIds, []string{*addr.AllocationId})
		}
	}

	natOut, err := ec2Client.DescribeNatGateways(ctx, &ec2.DescribeNatGatewaysInput{Filter: filters})
	if err != nil {
		return fmt.Errorf("failed to discover NAT Gateways: %w", err)
	}
	for _, nat := range natOut.NatGateways {
		if nat.NatGatewayId == nil {
			continue
		}
		if nat.State == ec2types.NatGatewayStateDeleted {
			continue
		}
		d.state.NatGatewayIds = mergeUniqueStrings(d.state.NatGatewayIds, []string{*nat.NatGatewayId})
	}

	securityGroupsOut, err := ec2Client.DescribeSecurityGroups(ctx, &ec2.DescribeSecurityGroupsInput{Filters: filters})
	if err != nil {
		return fmt.Errorf("failed to discover tagged security groups: %w", err)
	}

	for _, sg := range securityGroupsOut.SecurityGroups {
		if sg.GroupId == nil {
			continue
		}
		sgID := *sg.GroupId

		if d.state.ALBSGId == "" && isTaggedResourceType(sg.Tags, "security_group", "alb") {
			d.state.ALBSGId = sgID
			continue
		}

		if d.state.BaseSGId == "" && isTaggedResourceType(sg.Tags, "security_group", "base") {
			d.state.BaseSGId = sgID
			continue
		}

		if d.state.BaseSGId == "" {
			d.state.BaseSGId = sgID
		} else if d.state.ALBSGId == "" && sgID != d.state.BaseSGId {
			d.state.ALBSGId = sgID
		}
	}

	return nil
}

func (d *Deployer) discoverManagedInternetGateways(ctx context.Context) error {
	ec2Client, err := d.ec2DeleteClient()
	if err != nil {
		return err
	}

	filters := append(append([]ec2types.Filter{}, d.requiredTagFilters()...),
		ec2types.Filter{Name: aws.String(awstags.TagFilterName("resource")), Values: []string{"internet_gateway"}},
	)
	out, err := ec2Client.DescribeInternetGateways(ctx, &ec2.DescribeInternetGatewaysInput{Filters: filters})
	if err != nil {
		return fmt.Errorf("failed to discover managed internet gateways: %w", err)
	}

	discovered := make([]string, 0, len(out.InternetGateways))
	for _, igw := range out.InternetGateways {
		if igw.InternetGatewayId == nil {
			continue
		}
		discovered = append(discovered, *igw.InternetGatewayId)
	}
	d.state.ManagedInternetGatewayIds = append([]string(nil), discovered...)

	if d.state.InternetGatewayId == "" && len(discovered) > 0 {
		if d.state.VPCId != "" {
			attachedIGW, attachErr := discoverInternetGatewayAttachedToVPC(ctx, ec2Client, d.state.VPCId)
			if attachErr != nil {
				return attachErr
			}
			if attachedIGW != "" {
				d.state.InternetGatewayId = attachedIGW
				return nil
			}
		}
		d.state.InternetGatewayId = discovered[0]
	}

	return nil
}

func (d *Deployer) discoverManagedSecurityGroupsInVPC(ctx context.Context) error {
	if d.state.VPCId == "" {
		return nil
	}

	ec2Client, err := d.ec2DeleteClient()
	if err != nil {
		return err
	}

	out, err := ec2Client.DescribeSecurityGroups(ctx, &ec2.DescribeSecurityGroupsInput{
		Filters: []ec2types.Filter{
			{Name: aws.String("vpc-id"), Values: []string{d.state.VPCId}},
		},
	})
	if err != nil {
		return fmt.Errorf("failed to describe managed security groups in VPC: %w", err)
	}

	projectID := d.provider.ProjectID()
	for _, sg := range out.SecurityGroups {
		if sg.GroupId == nil {
			continue
		}
		if sg.GroupName != nil && *sg.GroupName == "default" {
			continue
		}
		tagMap := ec2ResourceTagsToMap(sg.Tags)
		if !awstags.BelongsToDeployProject(tagMap, projectID) {
			continue
		}
		d.state.ManagedSecurityGroupIds = mergeUniqueStrings(d.state.ManagedSecurityGroupIds, []string{*sg.GroupId})
	}

	return nil
}

func (d *Deployer) discoverAndMergeELBResources(ctx context.Context) error {
	elbv2Client, err := d.elbv2DeleteClient()
	if err != nil {
		return err
	}

	lbOut, err := elbv2Client.DescribeLoadBalancers(ctx, &elasticloadbalancingv2.DescribeLoadBalancersInput{})
	if err != nil {
		return fmt.Errorf("failed to list load balancers for tag discovery: %w", err)
	}

	for _, lb := range lbOut.LoadBalancers {
		if lb.LoadBalancerArn == nil {
			continue
		}

		arn := *lb.LoadBalancerArn
		tags, exists, err := d.readELBTags(ctx, arn)
		if err != nil {
			return err
		}
		if !exists || !hasRequiredDeleteTags(tags, d.provider.ProjectID(), d.provider.ProjectID()) {
			continue
		}

		if d.state.LoadBalancerArn == "" {
			d.state.LoadBalancerArn = arn
		}
		if d.state.LoadBalancerName == "" && lb.LoadBalancerName != nil {
			d.state.LoadBalancerName = *lb.LoadBalancerName
		}
		if d.state.LoadBalancerDNS == "" && lb.DNSName != nil {
			d.state.LoadBalancerDNS = *lb.DNSName
		}

		listenersOut, err := elbv2Client.DescribeListeners(ctx, &elasticloadbalancingv2.DescribeListenersInput{LoadBalancerArn: aws.String(arn)})
		if awsapierr.NotFound(err) {
			continue
		}
		if err != nil {
			return fmt.Errorf("failed to discover listeners for %s: %w", arn, err)
		}

		for _, listener := range listenersOut.Listeners {
			if listener.ListenerArn == nil {
				continue
			}

			listenerARN := *listener.ListenerArn
			listenerTags, listenerExists, err := d.readELBTags(ctx, listenerARN)
			if err != nil {
				return err
			}
			if !listenerExists || !hasRequiredDeleteTags(listenerTags, d.provider.ProjectID(), d.provider.ProjectID()) {
				continue
			}

			if listener.Protocol == elbtypes.ProtocolEnumHttps || aws.ToInt32(listener.Port) == 443 {
				if d.state.ListenerHTTPSArn == "" {
					d.state.ListenerHTTPSArn = listenerARN
				}
				continue
			}
			if d.state.ListenerArn == "" {
				d.state.ListenerArn = listenerARN
			}
		}
	}

	tgOut, err := elbv2Client.DescribeTargetGroups(ctx, &elasticloadbalancingv2.DescribeTargetGroupsInput{})
	if err != nil {
		return fmt.Errorf("failed to list target groups for tag discovery: %w", err)
	}

	if d.state.TargetGroupArn == "" {
		for _, tg := range tgOut.TargetGroups {
			if tg.TargetGroupArn == nil {
				continue
			}

			arn := *tg.TargetGroupArn
			tags, exists, err := d.readELBTags(ctx, arn)
			if err != nil {
				return err
			}
			if !exists || !hasRequiredDeleteTags(tags, d.provider.ProjectID(), d.provider.ProjectID()) {
				continue
			}

			d.state.TargetGroupArn = arn
			break
		}
	}

	return nil
}

func discoverTaggedPrivateRouteTables(routeTables []ec2types.RouteTable) []string {
	ids := make([]string, 0)
	for _, rt := range routeTables {
		if rt.RouteTableId == nil {
			continue
		}
		if isTaggedResourceType(rt.Tags, "route_table", "private") {
			ids = append(ids, *rt.RouteTableId)
		}
	}
	return ids
}

func (d *Deployer) requiredTagFilters() []ec2types.Filter {
	return []ec2types.Filter{
		{Name: aws.String(awstags.TagFilterName("managed")), Values: []string{"true"}},
		{Name: aws.String(awstags.TagFilterName("project_id")), Values: []string{d.provider.ProjectID()}},
		{Name: aws.String(awstags.TagFilterName("component")), Values: []string{"network"}},
	}
}

// isTaggedResourceType reports whether tags identify an LVX Deploy resource of the
// given kind. When suffix is non-empty (e.g. "public"/"private"), a bare
// lvx-deploy:resource match is not enough - scope, composite resource value, or Name
// must indicate the suffix. This prevents private subnets tagged only as
// lvx-deploy:resource=subnet from being classified as public.
func isTaggedResourceType(tags []ec2types.Tag, resource string, suffix string) bool {
	var resourceVal, scopeVal, nameVal string
	for _, tag := range tags {
		if tag.Key == nil || tag.Value == nil {
			continue
		}
		switch *tag.Key {
		case awstags.KeyResource:
			resourceVal = *tag.Value
		case awstags.Key("scope"):
			scopeVal = *tag.Value
		case "Name":
			nameVal = *tag.Value
		}
	}
	if resourceVal == "" {
		return false
	}

	resourceMatches := resourceVal == resource ||
		strings.HasPrefix(resourceVal, resource+"_") ||
		strings.HasPrefix(resourceVal, resource+"/")
	if !resourceMatches {
		return false
	}
	if suffix == "" {
		return resourceVal == resource
	}

	if scopeVal != "" {
		return scopeVal == suffix
	}
	if resourceVal != resource && strings.Contains(resourceVal, suffix) {
		return true
	}
	if nameIndicatesScope(nameVal, suffix) {
		return true
	}
	return false
}

func nameIndicatesScope(name, suffix string) bool {
	if name == "" || suffix == "" {
		return false
	}
	token := "-" + suffix
	return strings.Contains(name, token+"-") || strings.HasSuffix(name, token)
}

// sanitizeSubnetIDLists drops IDs that appear in both public and private lists.
// Private classification wins so foundation repair cannot re-associate private
// subnets onto the public (IGW) route table.
func (d *Deployer) sanitizeSubnetIDLists() {
	if d == nil || d.state == nil {
		return
	}
	privateSet := make(map[string]struct{}, len(d.state.PrivateSubnetIds))
	for _, id := range d.state.PrivateSubnetIds {
		if id == "" {
			continue
		}
		privateSet[id] = struct{}{}
	}
	if len(privateSet) == 0 {
		return
	}
	cleaned := make([]string, 0, len(d.state.PublicSubnetIds))
	for _, id := range d.state.PublicSubnetIds {
		if id == "" {
			continue
		}
		if _, isPrivate := privateSet[id]; isPrivate {
			continue
		}
		cleaned = append(cleaned, id)
	}
	d.state.PublicSubnetIds = cleaned
}

func mergeUniqueStrings(current []string, discovered []string) []string {
	if len(discovered) == 0 {
		return current
	}

	seen := make(map[string]struct{}, len(current)+len(discovered))
	merged := make([]string, 0, len(current)+len(discovered))

	for _, value := range current {
		if value == "" {
			continue
		}
		if _, exists := seen[value]; exists {
			continue
		}
		seen[value] = struct{}{}
		merged = append(merged, value)
	}

	for _, value := range discovered {
		if value == "" {
			continue
		}
		if _, exists := seen[value]; exists {
			continue
		}
		seen[value] = struct{}{}
		merged = append(merged, value)
	}

	return merged
}
