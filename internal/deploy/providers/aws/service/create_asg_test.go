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
	"fmt"
	"testing"

	"lvx-deploy/internal/types"
	"lvx-deploy/internal/types/plan"
	"lvx-deploy/internal/types/state"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/autoscaling"
	"github.com/aws/smithy-go"
)

type fakeProvider struct{}

func (fakeProvider) EC2() any              { return nil }
func (fakeProvider) ELBV2() any            { return nil }
func (fakeProvider) IAM() any              { return nil }
func (fakeProvider) AutoScaling() any      { return nil }
func (fakeProvider) Config() any           { return nil }
func (fakeProvider) ProjectID() string     { return "prj-test" }
func (fakeProvider) StagingBucket() string { return "lvx-test-bucket" }

type fakeASGMutateClient struct {
	ASGMutationAPI
	createErr   error
	updateInput *autoscaling.UpdateAutoScalingGroupInput
	updateCalls int
}

func (f *fakeASGMutateClient) AttachLoadBalancerTargetGroups(context.Context, *autoscaling.AttachLoadBalancerTargetGroupsInput, ...func(*autoscaling.Options)) (*autoscaling.AttachLoadBalancerTargetGroupsOutput, error) {
	return &autoscaling.AttachLoadBalancerTargetGroupsOutput{}, nil
}

func testASGFactory(asg ASGMutationAPI) ClientFactory {
	fake := &fakeClients{}
	return func(string) (Clients, error) {
		return Clients{EC2: fake, ELBV2: fake, IAM: fake, AutoScaling: fake, Logs: fake, S3: fake, ASGMutation: asg}, nil
	}
}

func (f *fakeASGMutateClient) CreateAutoScalingGroup(ctx context.Context, params *autoscaling.CreateAutoScalingGroupInput, optFns ...func(*autoscaling.Options)) (*autoscaling.CreateAutoScalingGroupOutput, error) {
	if f.createErr != nil {
		return nil, f.createErr
	}
	return &autoscaling.CreateAutoScalingGroupOutput{}, nil
}

func (f *fakeASGMutateClient) UpdateAutoScalingGroup(ctx context.Context, params *autoscaling.UpdateAutoScalingGroupInput, optFns ...func(*autoscaling.Options)) (*autoscaling.UpdateAutoScalingGroupOutput, error) {
	f.updateCalls++
	f.updateInput = params
	return &autoscaling.UpdateAutoScalingGroupOutput{}, nil
}

type alreadyExistsError struct{}

func (alreadyExistsError) Error() string                 { return "AlreadyExists: AutoScalingGroup already exists" }
func (alreadyExistsError) ErrorCode() string             { return "AlreadyExists" }
func (alreadyExistsError) ErrorMessage() string          { return "AutoScalingGroup already exists" }
func (alreadyExistsError) ErrorFault() smithy.ErrorFault { return smithy.FaultClient }

func TestCreateAutoScalingGroup_UpdatesWhenAlreadyExists(t *testing.T) {
	fake := &fakeASGMutateClient{createErr: alreadyExistsError{}}
	d := &Deployer{
		provider: fakeProvider{},
		service: types.Service{
			ID: "srv-test01",
			Plan: types.ServiceConfig{
				Scaling: plan.ServiceScaling{MinInstances: 2, MaxInstances: 4},
			},
		},
		state: &ServiceDeploymentState{
			LaunchTemplateID: "lt-abc",
			TargetGroupARN:   "arn:aws:elasticloadbalancing:us-west-2:123:targetgroup/tg/aaa",
			SubnetIDs:        []string{"subnet-1"},
		},
		clientFactory: testASGFactory(fake),
	}

	if err := d.createAutoScalingGroup(context.Background()); err != nil {
		t.Fatalf("createAutoScalingGroup: %v", err)
	}
	if fake.updateCalls != 1 {
		t.Fatalf("expected 1 UpdateAutoScalingGroup call, got %d", fake.updateCalls)
	}
	if fake.updateInput == nil {
		t.Fatal("expected update input")
	}
	if aws.ToInt32(fake.updateInput.MinSize) != 2 {
		t.Errorf("MinSize = %d, want 2", aws.ToInt32(fake.updateInput.MinSize))
	}
	if aws.ToInt32(fake.updateInput.MaxSize) != 4 {
		t.Errorf("MaxSize = %d, want 4", aws.ToInt32(fake.updateInput.MaxSize))
	}
	if fake.updateInput.DesiredCapacity != nil {
		t.Errorf("DesiredCapacity = %v, want omitted for elastic autoscaling", fake.updateInput.DesiredCapacity)
	}
	if d.state.AutoScalingGroupName != "lvx-prj-test-srv-test01" {
		t.Errorf("ASG name = %q", d.state.AutoScalingGroupName)
	}
	if lt := fake.updateInput.LaunchTemplate; lt == nil || aws.ToString(lt.LaunchTemplateId) != "lt-abc" {
		t.Errorf("LaunchTemplate = %#v, want lt-abc", fake.updateInput.LaunchTemplate)
	}
}

func TestCreateAutoScalingGroup_CreatePathNoUpdate(t *testing.T) {
	fake := &fakeASGMutateClient{}
	d := &Deployer{
		provider: fakeProvider{},
		service:  types.Service{ID: "srv-test01"},
		state: &ServiceDeploymentState{
			LaunchTemplateID: "lt-abc",
			TargetGroupARN:   "arn:tg",
			SubnetIDs:        []string{"subnet-1"},
		},
		clientFactory: testASGFactory(fake),
	}

	if err := d.createAutoScalingGroup(context.Background()); err != nil {
		t.Fatalf("createAutoScalingGroup: %v", err)
	}
	if fake.updateCalls != 0 {
		t.Fatalf("expected no update on create, got %d", fake.updateCalls)
	}
}

func TestScalingCapacity_DefaultsAndClamp(t *testing.T) {
	d := &Deployer{service: types.Service{}}
	cap := d.scalingCapacityPlan()
	if cap.Min != 1 || cap.Max != 1 || cap.Desired != 1 || cap.AutoscalingEnabled {
		t.Fatalf("defaults = %+v, want fixed 1/1/1", cap)
	}

	d.service.Plan.Scaling = plan.ServiceScaling{MinInstances: 3, MaxInstances: 2}
	cap = d.scalingCapacityPlan()
	if cap.Min != 3 || cap.Max != 3 || cap.Desired != 3 || cap.AutoscalingEnabled {
		t.Fatalf("clamped = %+v, want fixed 3/3/3", cap)
	}

	d.service.Plan.Scaling = plan.ServiceScaling{MinInstances: 1, MaxInstances: 5, ConcurrencyTarget: 1.8}
	cap = d.scalingCapacityPlan()
	if !cap.AutoscalingEnabled || cap.SetDesiredOnUpdate || cap.ConcurrencyTarget != 1.8 {
		t.Fatalf("elastic = %+v", cap)
	}

	d.service.Plan.Scaling = plan.ServiceScaling{MinInstances: 0, MaxInstances: 0}
	d.service.State.ReconciledScaling = &state.ServiceReconciledScaling{MinInstances: 1, MaxInstances: 1}
	cap = d.scalingCapacityPlan()
	if cap.Min != 0 || cap.Max != 0 || cap.Desired != 0 {
		t.Fatalf("scale-to-zero = %+v, want 0/0/0", cap)
	}
}

func TestBootstrapRequiredCapacity(t *testing.T) {
	tests := []struct {
		name    string
		service types.Service
		want    int32
	}{
		{
			name:    "new service defaults to one",
			service: types.Service{},
			want:    1,
		},
		{
			name: "fixed service waits for desired",
			service: types.Service{Plan: types.ServiceConfig{
				Scaling: plan.ServiceScaling{MinInstances: 2, MaxInstances: 2},
			}},
			want: 2,
		},
		{
			name: "elastic service waits for minimum",
			service: types.Service{Plan: types.ServiceConfig{
				Scaling: plan.ServiceScaling{MinInstances: 2, MaxInstances: 5},
			}},
			want: 2,
		},
		{
			name: "reconciled service can scale to zero",
			service: types.Service{
				Plan: types.ServiceConfig{
					Scaling: plan.ServiceScaling{MinInstances: 0, MaxInstances: 0},
				},
				State: types.ServiceState{
					ReconciledScaling: &state.ServiceReconciledScaling{MinInstances: 1, MaxInstances: 1},
				},
			},
			want: 0,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			d := &Deployer{service: tc.service}
			if got := d.bootstrapRequiredCapacity(); got != tc.want {
				t.Fatalf("bootstrapRequiredCapacity() = %d, want %d", got, tc.want)
			}
		})
	}
}

func TestBootstrapPopulationReady(t *testing.T) {
	if bootstrapPopulationReady(1, 1, 2, true) {
		t.Fatal("one ready instance must not satisfy a two-instance bootstrap target")
	}
	if !bootstrapPopulationReady(2, 2, 2, true) {
		t.Fatal("two ready instances should satisfy a two-instance bootstrap target")
	}
	if bootstrapPopulationReady(1, 2, 1, true) {
		t.Fatal("a healthy predecessor overlap must not satisfy an exact scale-in target")
	}
	if !bootstrapPopulationReady(1, 2, 1, false) {
		t.Fatal("elastic capacity above its minimum should satisfy bootstrap")
	}
	if bootstrapPopulationReady(0, 0, 0, true) {
		t.Fatal("zero capacity must be handled by skipping bootstrap, not a successful wait")
	}
}

func TestCreateAutoScalingGroup_FixedUpdateSetsDesired(t *testing.T) {
	fake := &fakeASGMutateClient{createErr: alreadyExistsError{}}
	d := &Deployer{
		provider: fakeProvider{},
		service: types.Service{
			ID: "srv-test01",
			Plan: types.ServiceConfig{
				Scaling: plan.ServiceScaling{MinInstances: 2, MaxInstances: 2},
			},
		},
		state: &ServiceDeploymentState{
			LaunchTemplateID: "lt-abc",
			TargetGroupARN:   "arn:aws:elasticloadbalancing:us-west-2:123:targetgroup/tg/aaa",
			SubnetIDs:        []string{"subnet-1"},
		},
		clientFactory: testASGFactory(fake),
	}
	if err := d.createAutoScalingGroup(context.Background()); err != nil {
		t.Fatalf("createAutoScalingGroup: %v", err)
	}
	if aws.ToInt32(fake.updateInput.DesiredCapacity) != 2 {
		t.Errorf("DesiredCapacity = %v, want 2", fake.updateInput.DesiredCapacity)
	}
}

func TestCreateAutoScalingGroup_RequiresLTAndTG(t *testing.T) {
	d := &Deployer{
		service:       types.Service{ID: "srv-test01"},
		state:         &ServiceDeploymentState{},
		clientFactory: func(string) (Clients, error) { return Clients{}, fmt.Errorf("should not be called") },
	}
	if err := d.createAutoScalingGroup(context.Background()); err == nil {
		t.Fatal("expected error when LT missing")
	}
	d.state.LaunchTemplateID = "lt-1"
	if err := d.createAutoScalingGroup(context.Background()); err == nil {
		t.Fatal("expected error when TG missing")
	}
}
