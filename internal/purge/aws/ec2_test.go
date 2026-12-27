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
	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/ec2"
	ec2types "github.com/aws/aws-sdk-go-v2/service/ec2/types"
	purgecore "lvx-deploy/internal/purge"
	"testing"

	"github.com/aws/smithy-go"
)

type networkFake struct {
	NetworkAPI
	foreign string
	writes  int
}

func (f *networkFake) DescribeTags(_ context.Context, in *ec2.DescribeTagsInput, _ ...func(*ec2.Options)) (*ec2.DescribeTagsOutput, error) {
	id := in.Filters[0].Values[0]
	project := "prj-test1234"
	if id == f.foreign {
		project = "prj-other123"
	}
	return &ec2.DescribeTagsOutput{Tags: []ec2types.TagDescription{{ResourceId: aws.String(id), Key: aws.String("lvx-deploy:managed"), Value: aws.String("true")}, {ResourceId: aws.String(id), Key: aws.String("lvx-deploy:project_id"), Value: aws.String(project)}}}, nil
}
func (f *networkFake) DescribeInternetGateways(context.Context, *ec2.DescribeInternetGatewaysInput, ...func(*ec2.Options)) (*ec2.DescribeInternetGatewaysOutput, error) {
	return &ec2.DescribeInternetGatewaysOutput{InternetGateways: []ec2types.InternetGateway{{InternetGatewayId: aws.String("igw-1"), Attachments: []ec2types.InternetGatewayAttachment{{VpcId: aws.String("vpc-foreign")}}}}}, nil
}
func (f *networkFake) DetachInternetGateway(context.Context, *ec2.DetachInternetGatewayInput, ...func(*ec2.Options)) (*ec2.DetachInternetGatewayOutput, error) {
	f.writes++
	return &ec2.DetachInternetGatewayOutput{}, nil
}
func (f *networkFake) DeleteInternetGateway(context.Context, *ec2.DeleteInternetGatewayInput, ...func(*ec2.Options)) (*ec2.DeleteInternetGatewayOutput, error) {
	f.writes++
	return &ec2.DeleteInternetGatewayOutput{}, nil
}
func (f *networkFake) DescribeRouteTables(context.Context, *ec2.DescribeRouteTablesInput, ...func(*ec2.Options)) (*ec2.DescribeRouteTablesOutput, error) {
	return &ec2.DescribeRouteTablesOutput{RouteTables: []ec2types.RouteTable{{RouteTableId: aws.String("rtb-1"), Associations: []ec2types.RouteTableAssociation{{RouteTableAssociationId: aws.String("rtbassoc-1"), SubnetId: aws.String("subnet-foreign")}}}}}, nil
}
func (f *networkFake) DisassociateRouteTable(context.Context, *ec2.DisassociateRouteTableInput, ...func(*ec2.Options)) (*ec2.DisassociateRouteTableOutput, error) {
	f.writes++
	return &ec2.DisassociateRouteTableOutput{}, nil
}
func (f *networkFake) DeleteRouteTable(context.Context, *ec2.DeleteRouteTableInput, ...func(*ec2.Options)) (*ec2.DeleteRouteTableOutput, error) {
	f.writes++
	return &ec2.DeleteRouteTableOutput{}, nil
}
func TestEC2DeletionRejectsForeignDependencies(t *testing.T) {
	scope := purgecore.Scope{AccountID: "123456789012", Region: "us-west-2", ProjectID: "prj-test1234"}
	for _, tt := range []struct{ kind, id, foreign string }{{"internet_gateway", "igw-1", "vpc-foreign"}, {"route_table", "rtb-1", "subnet-foreign"}} {
		f := &networkFake{foreign: tt.foreign}
		approved := map[string]struct{}{tt.id: {}, tt.foreign: {}}
		if _, err := DeleteProjectEC2(context.Background(), f, scope, tt.kind, tt.id, approved); err == nil || f.writes != 0 {
			t.Fatalf("expected %s refusal before mutation: %v", tt.kind, err)
		}
		f.foreign = ""
		if _, err := DeleteProjectEC2(context.Background(), f, scope, tt.kind, tt.id, approved); err != nil || f.writes != 2 {
			t.Fatalf("expected %s cleanup, writes=%d err=%v", tt.kind, f.writes, err)
		}
	}
}
func TestEC2DeletionRejectsUntaggedWorker(t *testing.T) {
	scope := purgecore.Scope{AccountID: "123456789012", Region: "us-west-2", ProjectID: "prj-test1234"}
	f := &networkFake{}
	if _, err := DeleteProjectEC2(context.Background(), f, scope, "ephemeral_instance", "i-123", map[string]struct{}{"i-123": {}}); err == nil {
		t.Fatal("expected lifecycle check")
	}
}

type sgFake struct {
	networkFake
	deletes, revokes int
}

func (f *sgFake) DeleteSecurityGroup(context.Context, *ec2.DeleteSecurityGroupInput, ...func(*ec2.Options)) (*ec2.DeleteSecurityGroupOutput, error) {
	f.deletes++
	if f.deletes == 1 {
		return nil, &smithy.GenericAPIError{Code: "DependencyViolation", Message: "in use"}
	}
	return &ec2.DeleteSecurityGroupOutput{}, nil
}
func (f *sgFake) DescribeSecurityGroups(_ context.Context, in *ec2.DescribeSecurityGroupsInput, _ ...func(*ec2.Options)) (*ec2.DescribeSecurityGroupsOutput, error) {
	if len(in.GroupIds) > 0 {
		return &ec2.DescribeSecurityGroupsOutput{SecurityGroups: []ec2types.SecurityGroup{{GroupId: aws.String("sg-target"), VpcId: aws.String("vpc-1")}}}, nil
	}
	return &ec2.DescribeSecurityGroupsOutput{SecurityGroups: []ec2types.SecurityGroup{{GroupId: aws.String("sg-ref"), VpcId: aws.String("vpc-1"), IpPermissions: []ec2types.IpPermission{{IpProtocol: aws.String("tcp"), FromPort: aws.Int32(80), ToPort: aws.Int32(80), UserIdGroupPairs: []ec2types.UserIdGroupPair{{GroupId: aws.String("sg-target")}, {GroupId: aws.String("sg-other")}}}}}}}, nil
}
func (f *sgFake) RevokeSecurityGroupIngress(_ context.Context, in *ec2.RevokeSecurityGroupIngressInput, _ ...func(*ec2.Options)) (*ec2.RevokeSecurityGroupIngressOutput, error) {
	if len(in.IpPermissions) != 1 || len(in.IpPermissions[0].UserIdGroupPairs) != 1 || aws.ToString(in.IpPermissions[0].UserIdGroupPairs[0].GroupId) != "sg-target" {
		panic("revoked unrelated permission")
	}
	f.revokes++
	return &ec2.RevokeSecurityGroupIngressOutput{}, nil
}
func TestDeleteSecurityGroupNeverRevokesForeignGroup(t *testing.T) {
	scope := purgecore.Scope{AccountID: "123456789012", Region: "us-west-2", ProjectID: "prj-test1234"}
	f := &sgFake{networkFake: networkFake{foreign: "sg-ref"}}
	approved := map[string]struct{}{"sg-target": {}, "sg-ref": {}}
	if _, err := DeleteProjectEC2(context.Background(), f, scope, "security_group", "sg-target", approved); err == nil || f.revokes != 0 {
		t.Fatalf("expected refusal before revocation: %v", err)
	}
	f = &sgFake{}
	if _, err := DeleteProjectEC2(context.Background(), f, scope, "security_group", "sg-target", map[string]struct{}{"sg-target": {}}); err == nil || f.revokes != 0 {
		t.Fatalf("expected unreviewed reference refusal: %v", err)
	}
	f = &sgFake{}
	if _, err := DeleteProjectEC2(context.Background(), f, scope, "security_group", "sg-target", approved); err != nil || f.revokes != 1 || f.deletes != 2 {
		t.Fatalf("expected scoped cleanup: %v revokes=%d deletes=%d", err, f.revokes, f.deletes)
	}
}
