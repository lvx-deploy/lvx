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

package service

import (
	"context"
	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/elasticloadbalancingv2"
	elbtypes "github.com/aws/aws-sdk-go-v2/service/elasticloadbalancingv2/types"
	"lvx-deploy/internal/types"
	"testing"
)

type fakeELBMutation struct {
	ELBMutationAPI
	createdPort int32
	deleted     bool
}

func (f *fakeELBMutation) CreateTargetGroup(_ context.Context, in *elasticloadbalancingv2.CreateTargetGroupInput, _ ...func(*elasticloadbalancingv2.Options)) (*elasticloadbalancingv2.CreateTargetGroupOutput, error) {
	f.createdPort = aws.ToInt32(in.Port)
	return &elasticloadbalancingv2.CreateTargetGroupOutput{TargetGroups: []elbtypes.TargetGroup{{TargetGroupArn: aws.String("arn:tg")}}}, nil
}
func (f *fakeELBMutation) DeleteTargetGroup(context.Context, *elasticloadbalancingv2.DeleteTargetGroupInput, ...func(*elasticloadbalancingv2.Options)) (*elasticloadbalancingv2.DeleteTargetGroupOutput, error) {
	f.deleted = true
	return &elasticloadbalancingv2.DeleteTargetGroupOutput{}, nil
}
func (f *fakeELBMutation) DescribeTargetHealth(context.Context, *elasticloadbalancingv2.DescribeTargetHealthInput, ...func(*elasticloadbalancingv2.Options)) (*elasticloadbalancingv2.DescribeTargetHealthOutput, error) {
	return &elasticloadbalancingv2.DescribeTargetHealthOutput{TargetHealthDescriptions: []elbtypes.TargetHealthDescription{{TargetHealth: &elbtypes.TargetHealth{State: elbtypes.TargetHealthStateEnumHealthy}}}}, nil
}

func TestELBMutationsAndHealthUseInjectedClient(t *testing.T) {
	fake := &fakeELBMutation{}
	audit := &fakeClients{}
	factory := func(string) (Clients, error) {
		return Clients{EC2: audit, ELBV2: audit, ELBMutation: fake, IAM: audit, AutoScaling: audit, Logs: audit, S3: audit}, nil
	}
	d := NewDeployer(fakeProvider{}, types.Service{ID: "srv-test"}, factory)
	d.state.Region = "us-west-2"
	d.state.VpcID = "vpc-test"
	if err := d.createServiceTargetGroup(context.Background()); err != nil {
		t.Fatal(err)
	}
	snapshot, err := PollTargetHealth(context.Background(), fake, d.state.TargetGroupARN)
	if err != nil || snapshot.Healthy != 1 || fake.createdPort != 8080 {
		t.Fatalf("snapshot=%+v port=%d err=%v", snapshot, fake.createdPort, err)
	}
	if err := d.deleteServiceTargetGroup(context.Background()); err != nil {
		t.Fatal(err)
	}
	if !fake.deleted {
		t.Fatal("target group was not deleted")
	}
}
