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
	"slices"
	"testing"

	awstags "lvx-deploy/internal/deploy/providers/aws/tags"
	"lvx-deploy/internal/types"
	"lvx-deploy/internal/types/common"
	"lvx-deploy/internal/types/state"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/ec2"
	ec2types "github.com/aws/aws-sdk-go-v2/service/ec2/types"
	"github.com/aws/smithy-go"
)

func TestReconcileFoundationAgainstAWS(t *testing.T) {
	for _, tc := range []struct {
		name          string
		publicRouteID string
	}{
		{name: "recovers tagged subnets and current routing", publicRouteID: "rtb-public"},
		{name: "incomplete inventory leaves public routing pending"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			client := &foundationReconcileEC2{
				t: t,
				routeTables: []ec2types.RouteTable{{
					RouteTableId: aws.String("rtb-private"),
					Associations: []ec2types.RouteTableAssociation{{SubnetId: aws.String("subnet-private")}},
				}},
			}
			if tc.publicRouteID != "" {
				client.routeTables = append(client.routeTables, ec2types.RouteTable{
					RouteTableId: aws.String(tc.publicRouteID),
					Associations: []ec2types.RouteTableAssociation{{SubnetId: aws.String("subnet-public")}},
					Routes: []ec2types.Route{{
						DestinationCidrBlock: aws.String("0.0.0.0/0"),
						GatewayId:            aws.String("igw-live"),
						State:                ec2types.RouteStateActive,
					}},
				})
			}
			d := NewDeployer(fakeTagProvider{}, types.Network{}, func(string) (Clients, error) {
				return Clients{EC2Delete: client}, nil
			})
			d.state = &NetworkDeploymentState{
				VPCId:                "vpc-test",
				InternetGatewayId:    "igw-stale",
				PublicSubnetIds:      []string{"subnet-stale-public"},
				PrivateSubnetIds:     []string{"subnet-stale-private"},
				PublicRouteTableId:   "rtb-stale",
				PrivateRouteTableIds: []string{"rtb-private"},
			}

			publicReady, privateReady, err := d.reconcileFoundationAgainstAWS(t.Context())
			if err != nil {
				t.Fatal(err)
			}
			if publicReady != (tc.publicRouteID != "") || !privateReady {
				t.Fatalf("unexpected routing readiness: public=%v private=%v", publicReady, privateReady)
			}
			if d.state.VPCId != "vpc-test" || d.state.InternetGatewayId != "igw-live" || d.state.PublicRouteTableId != tc.publicRouteID {
				t.Fatalf("unexpected reconciled VPC, gateway, or public route table: %+v", d.state)
			}
			if !slices.Equal(d.state.PublicSubnetIds, []string{"subnet-public"}) || !slices.Equal(d.state.PrivateSubnetIds, []string{"subnet-private"}) {
				t.Fatalf("unexpected reconciled subnets: public=%v private=%v", d.state.PublicSubnetIds, d.state.PrivateSubnetIds)
			}
			if !slices.Equal(d.state.PrivateRouteTableIds, []string{"rtb-private"}) {
				t.Fatalf("unexpected reconciled private route tables: %v", d.state.PrivateRouteTableIds)
			}
			tagCalls := client.fakeTagEC2.calls
			if len(tagCalls) != 1 || !slices.Equal(tagCalls[0].Resources, []string{"igw-live"}) {
				t.Fatalf("expected tagging only for the recovered gateway, got %+v", tagCalls)
			}
		})
	}
}

type foundationReconcileEC2 struct {
	fakeNetworkEC2
	fakeTagEC2
	t           *testing.T
	routeTables []ec2types.RouteTable
}

func (*foundationReconcileEC2) DescribeInternetGateways(_ context.Context, _ *ec2.DescribeInternetGatewaysInput, _ ...func(*ec2.Options)) (*ec2.DescribeInternetGatewaysOutput, error) {
	return &ec2.DescribeInternetGatewaysOutput{InternetGateways: []ec2types.InternetGateway{{
		InternetGatewayId: aws.String("igw-live"),
		Attachments: []ec2types.InternetGatewayAttachment{{
			VpcId: aws.String("vpc-test"),
			State: ec2types.AttachmentStatusAttached,
		}},
	}}}, nil
}

func (f *foundationReconcileEC2) DescribeSubnets(_ context.Context, input *ec2.DescribeSubnetsInput, _ ...func(*ec2.Options)) (*ec2.DescribeSubnetsOutput, error) {
	if len(input.SubnetIds) != 0 {
		return nil, &smithy.GenericAPIError{Code: "InvalidSubnetID.NotFound"}
	}
	for name, value := range map[string]string{"vpc-id": "vpc-test", awstags.TagFilterName("project_id"): "prj-test"} {
		if !slices.ContainsFunc(input.Filters, func(filter ec2types.Filter) bool {
			return aws.ToString(filter.Name) == name && slices.Equal(filter.Values, []string{value})
		}) {
			f.t.Fatalf("subnet discovery missing %s=%s: %+v", name, value, input.Filters)
		}
	}
	return &ec2.DescribeSubnetsOutput{Subnets: []ec2types.Subnet{
		{SubnetId: aws.String("subnet-public"), Tags: awstags.ToEC2Tags(map[string]string{awstags.KeyResource: "subnet_public"})},
		{SubnetId: aws.String("subnet-private"), Tags: awstags.ToEC2Tags(map[string]string{awstags.KeyResource: "subnet_private"})},
		{SubnetId: aws.String("subnet-unclassified"), Tags: awstags.ToEC2Tags(map[string]string{awstags.KeyResource: "subnet"})},
	}}, nil
}

func (f *foundationReconcileEC2) DescribeRouteTables(_ context.Context, input *ec2.DescribeRouteTablesInput, _ ...func(*ec2.Options)) (*ec2.DescribeRouteTablesOutput, error) {
	if len(input.RouteTableIds) == 0 {
		return &ec2.DescribeRouteTablesOutput{RouteTables: f.routeTables}, nil
	}
	out := &ec2.DescribeRouteTablesOutput{}
	for _, route := range f.routeTables {
		if slices.Contains(input.RouteTableIds, aws.ToString(route.RouteTableId)) {
			out.RouteTables = append(out.RouteTables, route)
		}
	}
	return out, nil
}

func TestInternetGatewayAttachmentReady(t *testing.T) {
	if !internetGatewayAttachmentReady(ec2types.AttachmentStatus("available")) {
		t.Fatal("expected available to count as attached")
	}
	if !internetGatewayAttachmentReady(ec2types.AttachmentStatusAttached) {
		t.Fatal("expected attached to count as attached")
	}
	if internetGatewayAttachmentReady(ec2types.AttachmentStatusDetached) {
		t.Fatal("expected detached to fail")
	}
}

func TestPublicRouteTableServesSubnets(t *testing.T) {
	rt := &ec2types.RouteTable{
		Routes: []ec2types.Route{
			{
				DestinationCidrBlock: aws.String("0.0.0.0/0"),
				GatewayId:            aws.String("igw-123"),
				State:                ec2types.RouteStateActive,
			},
		},
		Associations: []ec2types.RouteTableAssociation{
			{SubnetId: aws.String("subnet-a")},
			{SubnetId: aws.String("subnet-b")},
		},
	}

	if !publicRouteTableServesSubnets(rt, "igw-123", []string{"subnet-a", "subnet-b"}) {
		t.Fatal("expected route table to serve subnets")
	}
	if publicRouteTableServesSubnets(rt, "igw-other", []string{"subnet-a"}) {
		t.Fatal("expected mismatching IGW to fail")
	}
	if publicRouteTableServesSubnets(rt, "igw-123", []string{"subnet-a", "subnet-missing"}) {
		t.Fatal("expected missing subnet association to fail")
	}
}

func TestReconcilePublicRouteTableClearsStaleJournalID(t *testing.T) {
	state := &NetworkDeploymentState{
		InternetGatewayId:  "igw-123",
		PublicSubnetIds:    []string{"subnet-a"},
		PublicRouteTableId: "rtb-stale",
	}
	routeTables := []ec2types.RouteTable{
		{
			RouteTableId: aws.String("rtb-good"),
			Routes: []ec2types.Route{
				{
					DestinationCidrBlock: aws.String("0.0.0.0/0"),
					GatewayId:            aws.String("igw-123"),
					State:                ec2types.RouteStateActive,
				},
			},
			Associations: []ec2types.RouteTableAssociation{
				{SubnetId: aws.String("subnet-a")},
			},
		},
	}

	rtID, ready := reconcilePublicRouteTable(state, routeTables)
	if !ready || rtID != "rtb-good" {
		t.Fatalf("got rtID=%q ready=%v, want rtb-good true", rtID, ready)
	}
}

func TestReconcilePublicRouteTableMissingIGWRoute(t *testing.T) {
	state := &NetworkDeploymentState{
		InternetGatewayId:  "igw-123",
		PublicSubnetIds:    []string{"subnet-a"},
		PublicRouteTableId: "rtb-local-only",
	}
	routeTables := []ec2types.RouteTable{
		{
			RouteTableId: aws.String("rtb-local-only"),
			Routes: []ec2types.Route{
				{
					DestinationCidrBlock: aws.String("10.0.0.0/16"),
					GatewayId:            aws.String("local"),
					State:                ec2types.RouteStateActive,
				},
			},
			Associations: []ec2types.RouteTableAssociation{
				{SubnetId: aws.String("subnet-a")},
			},
		},
	}

	rtID, ready := reconcilePublicRouteTable(state, routeTables)
	if ready || rtID != "" {
		t.Fatalf("got rtID=%q ready=%v, want empty false", rtID, ready)
	}
}

func TestFoundationStepsRepairNeeded(t *testing.T) {
	readiness := map[string]bool{
		types.StepAWSCreateVPC:               true,
		types.StepAWSCreateIGW:               true,
		types.StepAWSCreateSubnetsPublic:     true,
		types.StepAWSCreateRouteTablesPublic: true,
		types.StepAWSAttachIGWRoutesPublic:   true,
		types.StepAWSAssociateRoutesPublic:   true,
	}
	if foundationStepsRepairNeeded(readiness) {
		t.Fatal("expected foundation ready")
	}

	readiness[types.StepAWSAssociateRoutesPublic] = false
	if !foundationStepsRepairNeeded(readiness) {
		t.Fatal("expected foundation repair when public routing is not ready")
	}
}

func TestPrivateRoutingAssociationsReady(t *testing.T) {
	rtbPrivate := "rtb-private"
	rtbPublic := "rtb-public"
	routeTables := []ec2types.RouteTable{
		{
			RouteTableId: aws.String(rtbPrivate),
			Associations: []ec2types.RouteTableAssociation{
				{SubnetId: aws.String("subnet-priv-a"), Main: aws.Bool(false)},
				{SubnetId: aws.String("subnet-priv-b"), Main: aws.Bool(false)},
			},
		},
		{
			RouteTableId: aws.String(rtbPublic),
			Associations: []ec2types.RouteTableAssociation{
				{SubnetId: aws.String("subnet-pub-a"), Main: aws.Bool(false)},
			},
		},
	}

	state := &NetworkDeploymentState{
		PrivateSubnetIds:     []string{"subnet-priv-a", "subnet-priv-b"},
		PrivateRouteTableIds: []string{rtbPrivate},
	}
	if !privateRoutingAssociationsReady(state, routeTables) {
		t.Fatal("expected private associations ready when all private subnets on private RT")
	}

	// Private subnet still on public RT - not ready.
	broken := []ec2types.RouteTable{
		{
			RouteTableId: aws.String(rtbPrivate),
			Associations: []ec2types.RouteTableAssociation{
				{SubnetId: aws.String("subnet-priv-a"), Main: aws.Bool(false)},
			},
		},
		{
			RouteTableId: aws.String(rtbPublic),
			Associations: []ec2types.RouteTableAssociation{
				{SubnetId: aws.String("subnet-priv-b"), Main: aws.Bool(false)},
			},
		},
	}
	if privateRoutingAssociationsReady(state, broken) {
		t.Fatal("expected not ready when a private subnet is on the public RT")
	}
}

func TestBuildStepReadiness_PublicRoutingReady(t *testing.T) {
	expected, err := BuildExpectedTopology("prj-1", "us-west-2", types.NetworkConfig{
		Foundation: types.NetworkFoundationConfig{ZoneCount: 2},
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	observed := ObservedNetworkState{
		VPC:                stateResource("vpc-1"),
		IGW:                stateResource("igw-1"),
		PublicSubnets:      []state.AWSDeployResource{{ID: "subnet-a"}, {ID: "subnet-b"}},
		PublicRouteTable:   stateResource("rtb-1"),
		PublicRoutingReady: false,
	}
	readiness := buildStepReadiness(expected, observed, false)
	for _, key := range []string{
		types.StepAWSCreateRouteTablesPublic,
		types.StepAWSAttachIGWRoutesPublic,
		types.StepAWSAssociateRoutesPublic,
	} {
		if readiness[key] {
			t.Fatalf("expected %s to be not ready without public routing", key)
		}
	}

	observed.PublicRoutingReady = true
	readiness = buildStepReadiness(expected, observed, false)
	for _, key := range []string{
		types.StepAWSCreateRouteTablesPublic,
		types.StepAWSAttachIGWRoutesPublic,
		types.StepAWSAssociateRoutesPublic,
	} {
		if !readiness[key] {
			t.Fatalf("expected %s to be ready when public routing is ready", key)
		}
	}
}

func stateResource(id string) state.AWSDeployResource {
	return state.AWSDeployResource{ID: id}
}

func TestBuildStepReadiness_StaleJournalEIPNotReady(t *testing.T) {
	expected, err := BuildExpectedTopology("prj-1", "us-west-2", types.NetworkConfig{
		Foundation: types.NetworkFoundationConfig{ZoneCount: 2},
		Edge: types.NetworkEdgeConfig{
			Enabled: true,
			Egress:  types.NetworkEdgeEgressConfig{NATMode: common.NATModeSingle},
		},
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !expected.NAT.Required {
		t.Fatal("expected NAT required for enabled edge")
	}

	observed := ObservedNetworkState{
		VPC:                stateResource("vpc-1"),
		IGW:                stateResource("igw-1"),
		PublicSubnets:      []state.AWSDeployResource{stateResource("subnet-pub-0")},
		PrivateSubnets:     []state.AWSDeployResource{stateResource("subnet-priv-0")},
		PublicRoutingReady: true,
		NATEIPs:            nil,
		NATGateways:        nil,
		PrivateRouteTables: []state.AWSDeployResource{stateResource("rtb-private")},
	}
	readiness := buildStepReadiness(expected, observed, false)
	if readiness[types.StepAWSCreateNATEIP] {
		t.Fatal("expected create NAT EIP step to be not ready when journal EIP is absent in AWS")
	}
}
