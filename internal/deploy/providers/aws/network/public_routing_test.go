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
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/ec2"
	ec2types "github.com/aws/aws-sdk-go-v2/service/ec2/types"
	"github.com/aws/smithy-go"
)

type fakeRoutingEC2 struct {
	createRouteCalls          int
	associateCalls            int
	replaceCalls              int
	describeRouteTableCalls   int
	describeRouteTableMissing int
	routeTables               map[string]ec2types.RouteTable
	associations              map[string]string
}

func (f *fakeRoutingEC2) DescribeRouteTables(_ context.Context, params *ec2.DescribeRouteTablesInput, _ ...func(*ec2.Options)) (*ec2.DescribeRouteTablesOutput, error) {
	if len(params.RouteTableIds) > 0 {
		f.describeRouteTableCalls++
		if f.describeRouteTableCalls <= f.describeRouteTableMissing {
			return nil, &smithy.GenericAPIError{Code: "InvalidRouteTableID.NotFound", Message: "not visible yet"}
		}
		rt, ok := f.routeTables[params.RouteTableIds[0]]
		if !ok {
			return &ec2.DescribeRouteTablesOutput{}, nil
		}
		return &ec2.DescribeRouteTablesOutput{RouteTables: []ec2types.RouteTable{rt}}, nil
	}
	for _, filter := range params.Filters {
		if aws.ToString(filter.Name) != "association.subnet-id" || len(filter.Values) == 0 {
			continue
		}
		subnetID := filter.Values[0]
		rtID, ok := f.associations[subnetID]
		if !ok {
			return &ec2.DescribeRouteTablesOutput{}, nil
		}
		rt := f.routeTables[rtID]
		return &ec2.DescribeRouteTablesOutput{RouteTables: []ec2types.RouteTable{rt}}, nil
	}
	rts := make([]ec2types.RouteTable, 0, len(f.routeTables))
	for _, rt := range f.routeTables {
		rts = append(rts, rt)
	}
	return &ec2.DescribeRouteTablesOutput{RouteTables: rts}, nil
}

func (f *fakeRoutingEC2) CreateRoute(_ context.Context, _ *ec2.CreateRouteInput, _ ...func(*ec2.Options)) (*ec2.CreateRouteOutput, error) {
	f.createRouteCalls++
	return &ec2.CreateRouteOutput{}, nil
}

func (f *fakeRoutingEC2) AssociateRouteTable(_ context.Context, params *ec2.AssociateRouteTableInput, _ ...func(*ec2.Options)) (*ec2.AssociateRouteTableOutput, error) {
	f.associateCalls++
	assocID := "assoc-new"
	subnetID := aws.ToString(params.SubnetId)
	rtID := aws.ToString(params.RouteTableId)
	f.associations[subnetID] = rtID
	rt := f.routeTables[rtID]
	rt.Associations = append(rt.Associations, ec2types.RouteTableAssociation{
		RouteTableAssociationId: aws.String(assocID),
		RouteTableId:            aws.String(rtID),
		SubnetId:                aws.String(subnetID),
	})
	f.routeTables[rtID] = rt
	return &ec2.AssociateRouteTableOutput{AssociationId: aws.String(assocID)}, nil
}

func (f *fakeRoutingEC2) ReplaceRouteTableAssociation(_ context.Context, params *ec2.ReplaceRouteTableAssociationInput, _ ...func(*ec2.Options)) (*ec2.ReplaceRouteTableAssociationOutput, error) {
	f.replaceCalls++
	rtID := aws.ToString(params.RouteTableId)
	for subnetID, currentRT := range f.associations {
		if currentRT == "" {
			continue
		}
		rt := f.routeTables[currentRT]
		for i, assoc := range rt.Associations {
			if aws.ToString(assoc.RouteTableAssociationId) == aws.ToString(params.AssociationId) {
				rt.Associations = append(rt.Associations[:i], rt.Associations[i+1:]...)
				f.routeTables[currentRT] = rt
				break
			}
		}
		_ = subnetID
	}
	for subnetID, currentRT := range f.associations {
		if currentRT != "" {
			continue
		}
		_ = subnetID
	}
	// Find subnet by old association id in any RT
	for subnetID, currentRTID := range f.associations {
		rt := f.routeTables[currentRTID]
		for _, assoc := range rt.Associations {
			if aws.ToString(assoc.RouteTableAssociationId) != aws.ToString(params.AssociationId) {
				continue
			}
			subnetID = aws.ToString(assoc.SubnetId)
			delete(f.associations, subnetID)
		}
		_ = rt
	}
	// Simpler: scan all associations
	for oldSubnetID, oldRTID := range f.associations {
		rt := f.routeTables[oldRTID]
		for i, assoc := range rt.Associations {
			if aws.ToString(assoc.RouteTableAssociationId) != aws.ToString(params.AssociationId) {
				continue
			}
			subnetID := aws.ToString(assoc.SubnetId)
			rt.Associations = append(rt.Associations[:i], rt.Associations[i+1:]...)
			f.routeTables[oldRTID] = rt
			f.associations[subnetID] = rtID
			newRT := f.routeTables[rtID]
			newRT.Associations = append(newRT.Associations, ec2types.RouteTableAssociation{
				RouteTableAssociationId: aws.String("assoc-replaced"),
				RouteTableId:            aws.String(rtID),
				SubnetId:                aws.String(subnetID),
			})
			f.routeTables[rtID] = newRT
			return &ec2.ReplaceRouteTableAssociationOutput{NewAssociationId: aws.String("assoc-replaced")}, nil
		}
		_ = oldSubnetID
	}
	return &ec2.ReplaceRouteTableAssociationOutput{NewAssociationId: aws.String("assoc-replaced")}, nil
}

func TestFindOrAdoptPublicRouteTable_Ready(t *testing.T) {
	state := &NetworkDeploymentState{
		InternetGatewayId:  "igw-1",
		PublicSubnetIds:    []string{"subnet-a"},
		PublicRouteTableId: "rtb-1",
	}
	routeTables := []ec2types.RouteTable{
		{
			RouteTableId: aws.String("rtb-1"),
			Routes: []ec2types.Route{
				{
					DestinationCidrBlock: aws.String("0.0.0.0/0"),
					GatewayId:            aws.String("igw-1"),
					State:                ec2types.RouteStateActive,
				},
			},
			Associations: []ec2types.RouteTableAssociation{
				{SubnetId: aws.String("subnet-a")},
			},
		},
	}

	rtID, ready := findOrAdoptPublicRouteTable(state, routeTables)
	if !ready || rtID != "rtb-1" {
		t.Fatalf("got rtID=%q ready=%v", rtID, ready)
	}
}

func TestEnsureIGWDefaultRoute_Idempotent(t *testing.T) {
	fake := &fakeRoutingEC2{
		routeTables: map[string]ec2types.RouteTable{
			"rtb-1": {
				RouteTableId: aws.String("rtb-1"),
				Routes: []ec2types.Route{
					{
						DestinationCidrBlock: aws.String("0.0.0.0/0"),
						GatewayId:            aws.String("igw-1"),
						State:                ec2types.RouteStateActive,
					},
				},
			},
		},
	}
	if err := ensureIGWDefaultRoute(context.Background(), fake, "rtb-1", "igw-1"); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if fake.createRouteCalls != 0 {
		t.Fatalf("createRouteCalls = %d", fake.createRouteCalls)
	}
}

func TestEnsureIGWDefaultRoute_RouteAlreadyExists(t *testing.T) {
	fake := &fakeRoutingEC2{
		routeTables: map[string]ec2types.RouteTable{
			"rtb-1": {RouteTableId: aws.String("rtb-1")},
		},
	}
	fakeCreate := &routeAlreadyExistsEC2{fakeRoutingEC2: fake}
	if err := ensureIGWDefaultRoute(context.Background(), fakeCreate, "rtb-1", "igw-1"); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestEnsureIGWDefaultRoute_RetriesNewRouteTableVisibility(t *testing.T) {
	fake := &fakeRoutingEC2{
		describeRouteTableMissing: 2,
		routeTables: map[string]ec2types.RouteTable{
			"rtb-new": {RouteTableId: aws.String("rtb-new")},
		},
	}
	out, err := describeRouteTableEventually(context.Background(), fake, "rtb-new", 3, 0*time.Second)
	if err != nil {
		t.Fatalf("describeRouteTableEventually: %v", err)
	}
	if len(out.RouteTables) != 1 || fake.describeRouteTableCalls != 3 {
		t.Fatalf("route tables = %d, calls = %d; want 1 table after 3 calls", len(out.RouteTables), fake.describeRouteTableCalls)
	}
}

type routeAlreadyExistsEC2 struct {
	*fakeRoutingEC2
}

func (f *routeAlreadyExistsEC2) CreateRoute(_ context.Context, _ *ec2.CreateRouteInput, _ ...func(*ec2.Options)) (*ec2.CreateRouteOutput, error) {
	f.createRouteCalls++
	return nil, &smithy.GenericAPIError{Code: "RouteAlreadyExists", Message: "exists"}
}

func TestEnsureSubnetAssociatedToRouteTable_AlreadyAssociated(t *testing.T) {
	fake := &fakeRoutingEC2{
		routeTables: map[string]ec2types.RouteTable{
			"rtb-1": {
				RouteTableId: aws.String("rtb-1"),
				Associations: []ec2types.RouteTableAssociation{
					{
						RouteTableAssociationId: aws.String("assoc-1"),
						RouteTableId:            aws.String("rtb-1"),
						SubnetId:                aws.String("subnet-a"),
					},
				},
			},
		},
		associations: map[string]string{"subnet-a": "rtb-1"},
	}
	if err := ensureSubnetAssociatedToRouteTable(context.Background(), fake, "rtb-1", "subnet-a"); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if fake.associateCalls != 0 || fake.replaceCalls != 0 {
		t.Fatalf("associate=%d replace=%d", fake.associateCalls, fake.replaceCalls)
	}
}

func TestEnsureSubnetAssociatedToRouteTable_ReplaceWrongRouteTable(t *testing.T) {
	fake := &fakeRoutingEC2{
		routeTables: map[string]ec2types.RouteTable{
			"rtb-old": {
				RouteTableId: aws.String("rtb-old"),
				Associations: []ec2types.RouteTableAssociation{
					{
						RouteTableAssociationId: aws.String("assoc-old"),
						RouteTableId:            aws.String("rtb-old"),
						SubnetId:                aws.String("subnet-a"),
					},
				},
			},
			"rtb-new": {RouteTableId: aws.String("rtb-new")},
		},
		associations: map[string]string{"subnet-a": "rtb-old"},
	}
	if err := ensureSubnetAssociatedToRouteTable(context.Background(), fake, "rtb-new", "subnet-a"); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if fake.replaceCalls != 1 {
		t.Fatalf("replaceCalls = %d", fake.replaceCalls)
	}
}
