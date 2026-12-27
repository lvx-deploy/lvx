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
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/ec2"
	ec2types "github.com/aws/aws-sdk-go-v2/service/ec2/types"
)

type fakeNetworkEC2Scanner struct {
	natGateways      []ec2types.NatGateway
	addresses        []ec2types.Address
	internetGateways []ec2types.InternetGateway
	routeTables      []ec2types.RouteTable
}

func (f *fakeNetworkEC2Scanner) DescribeInternetGateways(_ context.Context, _ *ec2.DescribeInternetGatewaysInput, _ ...func(*ec2.Options)) (*ec2.DescribeInternetGatewaysOutput, error) {
	return &ec2.DescribeInternetGatewaysOutput{InternetGateways: f.internetGateways}, nil
}

func (f *fakeNetworkEC2Scanner) DescribeNatGateways(_ context.Context, _ *ec2.DescribeNatGatewaysInput, _ ...func(*ec2.Options)) (*ec2.DescribeNatGatewaysOutput, error) {
	return &ec2.DescribeNatGatewaysOutput{NatGateways: f.natGateways}, nil
}

func (f *fakeNetworkEC2Scanner) DescribeAddresses(_ context.Context, _ *ec2.DescribeAddressesInput, _ ...func(*ec2.Options)) (*ec2.DescribeAddressesOutput, error) {
	return &ec2.DescribeAddressesOutput{Addresses: f.addresses}, nil
}

func (f *fakeNetworkEC2Scanner) DescribeVpcs(context.Context, *ec2.DescribeVpcsInput, ...func(*ec2.Options)) (*ec2.DescribeVpcsOutput, error) {
	return &ec2.DescribeVpcsOutput{}, nil
}

func (f *fakeNetworkEC2Scanner) DescribeSubnets(context.Context, *ec2.DescribeSubnetsInput, ...func(*ec2.Options)) (*ec2.DescribeSubnetsOutput, error) {
	return &ec2.DescribeSubnetsOutput{}, nil
}

func (f *fakeNetworkEC2Scanner) DescribeRouteTables(_ context.Context, _ *ec2.DescribeRouteTablesInput, _ ...func(*ec2.Options)) (*ec2.DescribeRouteTablesOutput, error) {
	return &ec2.DescribeRouteTablesOutput{RouteTables: f.routeTables}, nil
}

func (f *fakeNetworkEC2Scanner) DescribeSecurityGroups(context.Context, *ec2.DescribeSecurityGroupsInput, ...func(*ec2.Options)) (*ec2.DescribeSecurityGroupsOutput, error) {
	return &ec2.DescribeSecurityGroupsOutput{}, nil
}

func (f *fakeNetworkEC2Scanner) DescribeLaunchTemplates(context.Context, *ec2.DescribeLaunchTemplatesInput, ...func(*ec2.Options)) (*ec2.DescribeLaunchTemplatesOutput, error) {
	return &ec2.DescribeLaunchTemplatesOutput{}, nil
}

func (f *fakeNetworkEC2Scanner) DescribeImages(context.Context, *ec2.DescribeImagesInput, ...func(*ec2.Options)) (*ec2.DescribeImagesOutput, error) {
	return &ec2.DescribeImagesOutput{}, nil
}

func (f *fakeNetworkEC2Scanner) DescribeInstances(context.Context, *ec2.DescribeInstancesInput, ...func(*ec2.Options)) (*ec2.DescribeInstancesOutput, error) {
	return &ec2.DescribeInstancesOutput{}, nil
}

func networkTags(resource string) []ec2types.Tag {
	return []ec2types.Tag{
		{Key: aws.String("lvx-deploy:managed"), Value: aws.String("true")},
		{Key: aws.String("lvx-deploy:project_id"), Value: aws.String("prj-test")},
		{Key: aws.String("lvx-deploy:component"), Value: aws.String("network")},
		{Key: aws.String("lvx-deploy:resource"), Value: aws.String(resource)},
	}
}

func TestScanNatGateways_ReportsOrphanWhenNetworkMissing(t *testing.T) {
	scanner := &Scanner{
		projectID:      "prj-test",
		region:         "us-west-2",
		networkPresent: false,
		ec2: &fakeNetworkEC2Scanner{
			natGateways: []ec2types.NatGateway{
				{
					NatGatewayId: aws.String("nat-123"),
					State:        ec2types.NatGatewayStateAvailable,
					Tags:         networkTags("nat_gateway"),
				},
			},
		},
	}

	records, scanned, err := scanner.scanNatGateways(context.Background())
	if err != nil {
		t.Fatalf("scanNatGateways() error = %v", err)
	}
	if scanned != 1 {
		t.Fatalf("scanned = %d, want 1", scanned)
	}
	if len(records) != 1 {
		t.Fatalf("records = %d, want 1", len(records))
	}
	if records[0].ResourceType != "nat_gateway" || records[0].ResourceID != "nat-123" {
		t.Fatalf("unexpected record: %+v", records[0])
	}
	if records[0].DeletionOrder != deletionOrderNATGateway {
		t.Fatalf("deletion order = %d, want %d", records[0].DeletionOrder, deletionOrderNATGateway)
	}
}

func TestScanNatGateways_SkipsWhenNetworkPresent(t *testing.T) {
	scanner := &Scanner{
		projectID:      "prj-test",
		region:         "us-west-2",
		networkPresent: true,
		ec2: &fakeNetworkEC2Scanner{
			natGateways: []ec2types.NatGateway{
				{
					NatGatewayId: aws.String("nat-123"),
					State:        ec2types.NatGatewayStateAvailable,
					Tags:         networkTags("nat_gateway"),
				},
			},
		},
	}
	records, _, err := scanner.scanNatGateways(context.Background())
	if err != nil {
		t.Fatalf("scanNatGateways() error = %v", err)
	}
	if len(records) != 0 {
		t.Fatalf("records = %d, want 0 when network is in state", len(records))
	}
}

func TestScanNatElasticIPs_ReportsOrphanWhenNetworkMissing(t *testing.T) {
	scanner := &Scanner{
		projectID:      "prj-test",
		region:         "us-west-2",
		networkPresent: false,
		ec2: &fakeNetworkEC2Scanner{
			addresses: []ec2types.Address{
				{
					AllocationId: aws.String("eipalloc-123"),
					Tags:         networkTags("nat_eip"),
				},
			},
		},
	}

	records, scanned, err := scanner.scanNatElasticIPs(context.Background())
	if err != nil {
		t.Fatalf("scanNatElasticIPs() error = %v", err)
	}
	if scanned != 1 {
		t.Fatalf("scanned = %d, want 1", scanned)
	}
	if len(records) != 1 {
		t.Fatalf("records = %d, want 1", len(records))
	}
	if records[0].ResourceType != "nat_eip" || records[0].ResourceID != "eipalloc-123" {
		t.Fatalf("unexpected record: %+v", records[0])
	}
	if records[0].DeletionOrder != deletionOrderNATEIP {
		t.Fatalf("deletion order = %d, want %d", records[0].DeletionOrder, deletionOrderNATEIP)
	}
}

func TestScanInternetGateways_ReportsSurplusWhenNetworkPresent(t *testing.T) {
	scanner := &Scanner{
		projectID:      "prj-test",
		region:         "us-west-2",
		networkPresent: true,
		networkResources: NetworkResources{
			InternetGatewayID: "igw-canonical",
		},
		ec2: &fakeNetworkEC2Scanner{
			internetGateways: []ec2types.InternetGateway{
				{
					InternetGatewayId: aws.String("igw-canonical"),
					Attachments: []ec2types.InternetGatewayAttachment{
						{State: ec2types.AttachmentStatus("available"), VpcId: aws.String("vpc-1")},
					},
					Tags: networkTags("internet_gateway"),
				},
				{
					InternetGatewayId: aws.String("igw-surplus"),
					Tags:              networkTags("internet_gateway"),
				},
			},
		},
	}

	records, scanned, err := scanner.scanInternetGateways(context.Background())
	if err != nil {
		t.Fatalf("scanInternetGateways() error = %v", err)
	}
	if scanned != 2 {
		t.Fatalf("scanned = %d, want 2", scanned)
	}
	if len(records) != 1 || records[0].ResourceID != "igw-surplus" {
		t.Fatalf("records = %+v", records)
	}
}

func TestScanRouteTables_ReportsSurplusWhenNetworkPresent(t *testing.T) {
	scanner := &Scanner{
		projectID:      "prj-test",
		region:         "us-west-2",
		networkPresent: true,
		networkResources: NetworkResources{
			RouteTableIDs: map[string]struct{}{"rtb-canonical": {}},
		},
		ec2: &fakeNetworkEC2Scanner{
			routeTables: []ec2types.RouteTable{
				{
					RouteTableId: aws.String("rtb-canonical"),
					Tags:         networkTags("route_table"),
					Associations: []ec2types.RouteTableAssociation{
						{SubnetId: aws.String("subnet-a")},
					},
				},
				{
					RouteTableId: aws.String("rtb-surplus"),
					Tags:         networkTags("route_table"),
				},
			},
		},
	}

	records, scanned, err := scanner.scanRouteTables(context.Background())
	if err != nil {
		t.Fatalf("scanRouteTables() error = %v", err)
	}
	if scanned != 2 {
		t.Fatalf("scanned = %d, want 2", scanned)
	}
	if len(records) != 1 || records[0].ResourceID != "rtb-surplus" {
		t.Fatalf("records = %+v", records)
	}
}
