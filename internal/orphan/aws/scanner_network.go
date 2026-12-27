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
	"fmt"
	"lvx-deploy/internal/orphan"

	"context"
	ec2types "github.com/aws/aws-sdk-go-v2/service/ec2/types"
	"strings"

	"github.com/aws/aws-sdk-go-v2/aws"

	awstags "lvx-deploy/internal/deploy/providers/aws/tags"

	"github.com/aws/aws-sdk-go-v2/service/ec2"
)

func (s *Scanner) scanVPCs(ctx context.Context) ([]orphan.Record, int, error) {
	out, err := s.ec2.DescribeVpcs(ctx, &ec2.DescribeVpcsInput{Filters: s.baseFilters()})
	if err != nil {
		return nil, 0, fmt.Errorf("listing tagged vpcs: %w", err)
	}

	records := make([]orphan.Record, 0)
	scanned := 0
	for _, vpc := range out.Vpcs {
		resourceID := aws.ToString(vpc.VpcId)
		if resourceID == "" {
			continue
		}
		scanned++

		tagMap := toTagMap(vpc.Tags)
		record, ok := s.orphanRecord("vpc", resourceID, tagMap, deletionOrderVPC)
		if ok {
			records = append(records, record)
		}
	}

	return records, scanned, nil
}

func (s *Scanner) scanInternetGateways(ctx context.Context) ([]orphan.Record, int, error) {
	out, err := s.ec2.DescribeInternetGateways(ctx, &ec2.DescribeInternetGatewaysInput{Filters: s.baseFilters()})
	if err != nil {
		return nil, 0, fmt.Errorf("listing tagged internet gateways: %w", err)
	}

	records := make([]orphan.Record, 0)
	scanned := 0
	for _, igw := range out.InternetGateways {
		resourceID := aws.ToString(igw.InternetGatewayId)
		if resourceID == "" {
			continue
		}
		scanned++

		tagMap := toTagMap(igw.Tags)
		if s.networkPresent {
			if record, ok := s.surplusInternetGatewayRecord(resourceID, tagMap, igw); ok {
				records = append(records, record)
			}
			continue
		}
		record, ok := s.orphanRecord("internet_gateway", resourceID, tagMap, deletionOrderInternetGW)
		if ok {
			records = append(records, record)
		}
	}

	return records, scanned, nil
}

func (s *Scanner) scanSubnets(ctx context.Context) ([]orphan.Record, int, error) {
	out, err := s.ec2.DescribeSubnets(ctx, &ec2.DescribeSubnetsInput{Filters: s.baseFilters()})
	if err != nil {
		return nil, 0, fmt.Errorf("listing tagged subnets: %w", err)
	}

	records := make([]orphan.Record, 0)
	scanned := 0
	for _, subnet := range out.Subnets {
		resourceID := aws.ToString(subnet.SubnetId)
		if resourceID == "" {
			continue
		}
		scanned++

		tagMap := toTagMap(subnet.Tags)
		record, ok := s.orphanRecord("subnet", resourceID, tagMap, deletionOrderSubnet)
		if ok {
			records = append(records, record)
		}
	}

	return records, scanned, nil
}

func (s *Scanner) scanNatGateways(ctx context.Context) ([]orphan.Record, int, error) {
	out, err := s.ec2.DescribeNatGateways(ctx, &ec2.DescribeNatGatewaysInput{Filter: s.baseFilters()})
	if err != nil {
		return nil, 0, fmt.Errorf("listing tagged NAT gateways: %w", err)
	}

	records := make([]orphan.Record, 0)
	scanned := 0
	for _, natGateway := range out.NatGateways {
		resourceID := aws.ToString(natGateway.NatGatewayId)
		if resourceID == "" {
			continue
		}
		if natGateway.State == ec2types.NatGatewayStateDeleted {
			continue
		}
		scanned++

		tagMap := toTagMap(natGateway.Tags)
		if awstags.TagValue(tagMap, "resource") != "nat_gateway" {
			continue
		}
		record, ok := s.orphanRecord("nat_gateway", resourceID, tagMap, deletionOrderNATGateway)
		if ok {
			records = append(records, record)
		}
	}

	return records, scanned, nil
}

func (s *Scanner) scanNatElasticIPs(ctx context.Context) ([]orphan.Record, int, error) {
	out, err := s.ec2.DescribeAddresses(ctx, &ec2.DescribeAddressesInput{Filters: s.baseFilters()})
	if err != nil {
		return nil, 0, fmt.Errorf("listing tagged NAT Elastic IPs: %w", err)
	}

	records := make([]orphan.Record, 0)
	scanned := 0
	for _, addr := range out.Addresses {
		resourceID := aws.ToString(addr.AllocationId)
		if resourceID == "" {
			continue
		}
		scanned++

		tagMap := toTagMap(addr.Tags)
		if awstags.TagValue(tagMap, "resource") != "nat_eip" {
			continue
		}
		record, ok := s.orphanRecord("nat_eip", resourceID, tagMap, deletionOrderNATEIP)
		if ok {
			records = append(records, record)
		}
	}

	return records, scanned, nil
}

func (s *Scanner) scanRouteTables(ctx context.Context) ([]orphan.Record, int, error) {
	out, err := s.ec2.DescribeRouteTables(ctx, &ec2.DescribeRouteTablesInput{Filters: s.baseFilters()})
	if err != nil {
		return nil, 0, fmt.Errorf("listing tagged route tables: %w", err)
	}

	records := make([]orphan.Record, 0)
	scanned := 0
	for _, routeTable := range out.RouteTables {
		resourceID := aws.ToString(routeTable.RouteTableId)
		if resourceID == "" {
			continue
		}
		scanned++

		tagMap := toTagMap(routeTable.Tags)
		if s.networkPresent {
			if record, ok := s.surplusRouteTableRecord(resourceID, tagMap, routeTable); ok {
				records = append(records, record)
			}
			continue
		}
		record, ok := s.orphanRecord("route_table", resourceID, tagMap, deletionOrderRouteTable)
		if ok {
			records = append(records, record)
		}
	}

	return records, scanned, nil
}

func (s *Scanner) scanSecurityGroups(ctx context.Context) ([]orphan.Record, int, error) {
	out, err := s.ec2.DescribeSecurityGroups(ctx, &ec2.DescribeSecurityGroupsInput{Filters: s.baseFilters()})
	if err != nil {
		return nil, 0, fmt.Errorf("listing tagged security groups: %w", err)
	}

	records := make([]orphan.Record, 0)
	scanned := 0
	for _, securityGroup := range out.SecurityGroups {
		resourceID := aws.ToString(securityGroup.GroupId)
		if resourceID == "" {
			continue
		}
		tagMap := toTagMap(securityGroup.Tags)
		// Skip non-network components (AWS API filter handles this in prod;
		// guard here prevents false positives when fakes ignore filters).
		if component := awstags.TagValue(tagMap, "component"); component != "" && component != "network" {
			continue
		}
		scanned++

		record, ok := s.orphanRecord("security_group", resourceID, tagMap, deletionOrderSecurityGroup)
		if ok {
			records = append(records, record)
		}
	}

	return records, scanned, nil
}

func (s *Scanner) surplusInternetGatewayRecord(resourceID string, tagMap map[string]string, igw ec2types.InternetGateway) (orphan.Record, bool) {
	if awstags.TagValue(tagMap, "component") != "network" {
		return orphan.Record{}, false
	}
	if resourceIDMatchesKnown(resourceID, s.networkResources.InternetGatewayID) {
		return orphan.Record{}, false
	}
	if internetGatewayHasAttachment(igw) {
		return orphan.Record{}, false
	}
	return orphan.Record{
		Provider:      "aws",
		Region:        s.region,
		Service:       "ec2",
		ResourceType:  "internet_gateway",
		ResourceID:    resourceID,
		Name:          strings.TrimSpace(tagMap["Name"]),
		ComponentID:   "network",
		Reason:        orphan.ReasonSurplusInternetGateway,
		DeletionOrder: deletionOrderInternetGW,
		Tags:          tagMap,
	}, true
}

func (s *Scanner) surplusRouteTableRecord(resourceID string, tagMap map[string]string, routeTable ec2types.RouteTable) (orphan.Record, bool) {
	if awstags.TagValue(tagMap, "component") != "network" {
		return orphan.Record{}, false
	}
	if s.networkResources.HasRouteTable(resourceID) {
		return orphan.Record{}, false
	}
	if routeTableHasExplicitSubnetAssociations(routeTable.Associations) {
		return orphan.Record{}, false
	}
	return orphan.Record{
		Provider:      "aws",
		Region:        s.region,
		Service:       "ec2",
		ResourceType:  "route_table",
		ResourceID:    resourceID,
		Name:          strings.TrimSpace(tagMap["Name"]),
		ComponentID:   "network",
		Reason:        orphan.ReasonSurplusRouteTable,
		DeletionOrder: deletionOrderRouteTable,
		Tags:          tagMap,
	}, true
}

func internetGatewayHasAttachment(igw ec2types.InternetGateway) bool {
	for _, attachment := range igw.Attachments {
		state := strings.TrimSpace(string(attachment.State))
		if state == "available" || strings.EqualFold(state, "attached") {
			return true
		}
	}
	return false
}

func routeTableHasExplicitSubnetAssociations(associations []ec2types.RouteTableAssociation) bool {
	for _, assoc := range associations {
		if assoc.Main != nil && *assoc.Main {
			continue
		}
		if aws.ToString(assoc.SubnetId) != "" {
			return true
		}
	}
	return false
}
