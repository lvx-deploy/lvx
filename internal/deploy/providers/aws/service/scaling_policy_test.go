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
	"testing"

	"lvx-deploy/internal/types"
	"lvx-deploy/internal/types/plan"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/autoscaling"
	asgtypes "github.com/aws/aws-sdk-go-v2/service/autoscaling/types"
)

type fakeASGScalingPolicyClient struct {
	ASGMutationAPI
	putInput    *autoscaling.PutScalingPolicyInput
	putCalls    int
	deleteCalls int
	describeOut *autoscaling.DescribePoliciesOutput
	describeErr error
}

func (f *fakeASGScalingPolicyClient) PutScalingPolicy(ctx context.Context, params *autoscaling.PutScalingPolicyInput, optFns ...func(*autoscaling.Options)) (*autoscaling.PutScalingPolicyOutput, error) {
	f.putCalls++
	f.putInput = params
	return &autoscaling.PutScalingPolicyOutput{}, nil
}

func (f *fakeASGScalingPolicyClient) DeletePolicy(ctx context.Context, params *autoscaling.DeletePolicyInput, optFns ...func(*autoscaling.Options)) (*autoscaling.DeletePolicyOutput, error) {
	f.deleteCalls++
	return &autoscaling.DeletePolicyOutput{}, nil
}

func (f *fakeASGScalingPolicyClient) DescribePolicies(ctx context.Context, params *autoscaling.DescribePoliciesInput, optFns ...func(*autoscaling.Options)) (*autoscaling.DescribePoliciesOutput, error) {
	if f.describeErr != nil {
		return nil, f.describeErr
	}
	if f.describeOut != nil {
		return f.describeOut, nil
	}
	return &autoscaling.DescribePoliciesOutput{}, nil
}

func TestConcurrencyPolicyUsesFleetMetricAndDetectsDrift(t *testing.T) {
	fake := &fakeASGScalingPolicyClient{}
	d := &Deployer{provider: fakeProvider{}, service: types.Service{ID: "srv-test", Plan: types.ServiceConfig{Scaling: plan.ServiceScaling{MinInstances: 1, MaxInstances: 3, ConcurrencyTarget: 1.8}}}, state: &ServiceDeploymentState{AutoScalingGroupName: "asg", TargetGroupARN: "arn:aws:elasticloadbalancing:us-west-2:123:targetgroup/tg/aaa"}, clientFactory: testASGFactory(fake)}
	if err := d.reconcileAutoScalingScalingPolicy(context.Background()); err != nil {
		t.Fatal(err)
	}
	cfg := fake.putInput.TargetTrackingConfiguration
	q := cfg.CustomizedMetricSpecification.Metrics[0]
	if aws.ToString(fake.putInput.PolicyName) != asgScalingPolicyName || aws.ToFloat64(cfg.TargetValue) != 1.8 || aws.ToString(q.MetricStat.Metric.Namespace) != "LVXDeploy/Service" || aws.ToString(q.MetricStat.Metric.MetricName) != "ChatRequestsInFlightPerHealthyTargetMean" || aws.ToString(q.MetricStat.Stat) != "Average" || aws.ToInt32(q.MetricStat.Period) != 60 {
		t.Fatalf("unexpected policy: %#v", fake.putInput)
	}
	dims := q.MetricStat.Metric.Dimensions
	if len(dims) != 2 || aws.ToString(dims[0].Name) != "ProjectId" || aws.ToString(dims[0].Value) != "prj-test" || aws.ToString(dims[1].Name) != "ServiceId" || aws.ToString(dims[1].Value) != "srv-test" {
		t.Fatalf("dimensions: %#v", dims)
	}
	pol := asgtypes.ScalingPolicy{PolicyType: aws.String("TargetTrackingScaling"), TargetTrackingConfiguration: cfg}
	if !d.scalingPolicySpecMatches(pol) {
		t.Fatal("correct metric did not match")
	}
	q.MetricStat.Metric.Dimensions[1].Value = aws.String("srv-other")
	if d.scalingPolicySpecMatches(pol) {
		t.Fatal("wrong service dimension matched")
	}
	q.MetricStat.Metric.Dimensions[1].Value = aws.String("srv-test")
	q.MetricStat.Unit = aws.String("Seconds")
	if d.scalingPolicySpecMatches(pol) {
		t.Fatal("wrong unit matched")
	}
	q.MetricStat.Unit = nil
	cfg.CustomizedMetricSpecification.Metrics[0].ReturnData = aws.Bool(false)
	if d.scalingPolicySpecMatches(pol) {
		t.Fatal("non-returning query matched")
	}
}

func TestElasticPolicyDefaultsTargetForOmittedPlanValue(t *testing.T) {
	fake := &fakeASGScalingPolicyClient{}
	d := &Deployer{provider: fakeProvider{}, service: types.Service{ID: "srv-test", Plan: types.ServiceConfig{Scaling: plan.ServiceScaling{MinInstances: 1, MaxInstances: 3}}}, state: &ServiceDeploymentState{AutoScalingGroupName: "asg", TargetGroupARN: "arn:tg"}, clientFactory: testASGFactory(fake)}
	if err := d.reconcileAutoScalingScalingPolicy(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got := aws.ToFloat64(fake.putInput.TargetTrackingConfiguration.TargetValue); got != 1 {
		t.Fatalf("target = %v, want 1", got)
	}
}

func TestReconcileAutoScalingScalingPolicy_DeleteFixed(t *testing.T) {
	fake := &fakeASGScalingPolicyClient{describeOut: &autoscaling.DescribePoliciesOutput{ScalingPolicies: []asgtypes.ScalingPolicy{{PolicyName: aws.String(asgScalingPolicyName)}}}}
	d := &Deployer{provider: fakeProvider{}, service: types.Service{Plan: types.ServiceConfig{Scaling: plan.ServiceScaling{MinInstances: 2, MaxInstances: 2}}}, state: &ServiceDeploymentState{AutoScalingGroupName: "asg", TargetGroupARN: "arn:tg"}, clientFactory: testASGFactory(fake)}
	if err := d.reconcileAutoScalingScalingPolicy(context.Background()); err != nil {
		t.Fatal(err)
	}
	if fake.putCalls != 0 || fake.deleteCalls != 1 {
		t.Fatalf("put=%d delete=%d", fake.putCalls, fake.deleteCalls)
	}
}

func TestConcurrencyRejectsMissingTargetScaleToZeroAndInvalidValues(t *testing.T) {
	for _, p := range []scalingCapacityPlan{{Min: 1, Max: 3, AutoscalingEnabled: true}, {Min: 0, Max: 3, AutoscalingEnabled: true, ConcurrencyTarget: 2}, {ConcurrencyTarget: -1}} {
		if err := validateScalingPlan(p); err == nil {
			t.Fatalf("accepted invalid plan: %+v", p)
		}
	}
	if err := validateScalingPlan(scalingCapacityPlan{Min: 1, Max: 3, AutoscalingEnabled: true, ConcurrencyTarget: 2}); err != nil {
		t.Fatal(err)
	}
}
