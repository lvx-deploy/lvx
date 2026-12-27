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

	"lvx-deploy/internal/scalingtelemetry"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/autoscaling"
	asgtypes "github.com/aws/aws-sdk-go-v2/service/autoscaling/types"
)

// asgScalingPolicyAPI is the Auto Scaling surface used for target-tracking policies.
type asgScalingPolicyAPI interface {
	PutScalingPolicy(ctx context.Context, params *autoscaling.PutScalingPolicyInput, optFns ...func(*autoscaling.Options)) (*autoscaling.PutScalingPolicyOutput, error)
	DeletePolicy(ctx context.Context, params *autoscaling.DeletePolicyInput, optFns ...func(*autoscaling.Options)) (*autoscaling.DeletePolicyOutput, error)
	DescribePolicies(ctx context.Context, params *autoscaling.DescribePoliciesInput, optFns ...func(*autoscaling.Options)) (*autoscaling.DescribePoliciesOutput, error)
}

// reconcileAutoScalingScalingPolicy creates, updates, or removes the target-tracking
// policy for elastic services (min < max). Fixed-size services must not retain a policy.
func (d *Deployer) reconcileAutoScalingScalingPolicy(ctx context.Context) error {
	if d.state.AutoScalingGroupName == "" {
		return fmt.Errorf("auto scaling group name is not set; ensure the ASG create step ran first")
	}
	if d.state.TargetGroupARN == "" {
		return fmt.Errorf("target group ARN is not set; ensure the TG create step ran first")
	}

	plan := d.scalingCapacityPlan()
	if err := validateScalingPlan(plan); err != nil {
		return err
	}
	client, err := d.asgClient()
	if err != nil {
		return err
	}

	if !plan.AutoscalingEnabled {
		return d.deleteAutoScalingScalingPolicyIfExists(ctx, client, d.state.AutoScalingGroupName)
	}

	query, target, err := d.scalingMetricQuery(plan)
	if err != nil {
		return err
	}

	_, err = client.PutScalingPolicy(ctx, &autoscaling.PutScalingPolicyInput{
		AutoScalingGroupName: aws.String(d.state.AutoScalingGroupName),
		PolicyName:           aws.String(asgScalingPolicyName),
		PolicyType:           aws.String("TargetTrackingScaling"),
		TargetTrackingConfiguration: &asgtypes.TargetTrackingConfiguration{
			TargetValue: aws.Float64(target),
			CustomizedMetricSpecification: &asgtypes.CustomizedMetricSpecification{
				Metrics: []asgtypes.TargetTrackingMetricDataQuery{query},
			},
		},
	})
	if err != nil {
		return fmt.Errorf("failed to put ASG target-tracking scaling policy %q: %w", asgScalingPolicyName, err)
	}
	d.state.ASGScalingPolicyPresent = true
	d.state.ASGScalingPolicyTargetKnown = true
	d.state.ASGScalingPolicyTargetValue = target
	d.state.ASGScalingPolicySpecMatches = true
	return nil
}

func (d *Deployer) scalingMetricQuery(plan scalingCapacityPlan) (asgtypes.TargetTrackingMetricDataQuery, float64, error) {
	if d.provider.ProjectID() == "" || d.service.ID == "" {
		return asgtypes.TargetTrackingMetricDataQuery{}, 0, fmt.Errorf("project and service IDs are required for concurrency autoscaling")
	}
	metric := asgtypes.Metric{Namespace: aws.String(scalingtelemetry.Namespace), MetricName: aws.String(scalingtelemetry.MetricName), Dimensions: []asgtypes.MetricDimension{{Name: aws.String("ProjectId"), Value: aws.String(d.provider.ProjectID())}, {Name: aws.String("ServiceId"), Value: aws.String(d.service.ID)}}}
	return asgtypes.TargetTrackingMetricDataQuery{Id: aws.String("inFlightPerHealthyTarget"), ReturnData: aws.Bool(true), MetricStat: &asgtypes.TargetTrackingMetricStat{Metric: &metric, Stat: aws.String("Average"), Period: aws.Int32(60)}}, plan.ConcurrencyTarget, nil
}

// scalingPolicySpecMatches checks the metric identity and dimensions as well as
// the target value; equal numerical targets alone do not prove a migration.
func (d *Deployer) scalingPolicySpecMatches(pol asgtypes.ScalingPolicy) bool {
	cfg := pol.TargetTrackingConfiguration
	if cfg == nil || cfg.CustomizedMetricSpecification == nil || aws.ToBool(cfg.DisableScaleIn) {
		return false
	}
	queries := cfg.CustomizedMetricSpecification.Metrics
	want, _, err := d.scalingMetricQuery(d.scalingCapacityPlan())
	if err != nil || len(queries) != 1 || queries[0].MetricStat == nil || queries[0].MetricStat.Metric == nil {
		return false
	}
	if queries[0].ReturnData != nil && !aws.ToBool(queries[0].ReturnData) {
		return false
	}
	if pol.PolicyType != nil && aws.ToString(pol.PolicyType) != "TargetTrackingScaling" {
		return false
	}
	got := queries[0].MetricStat
	if aws.ToString(got.Unit) != "" {
		return false
	}
	if aws.ToString(got.Stat) != aws.ToString(want.MetricStat.Stat) || (aws.ToInt32(got.Period) != 0 && aws.ToInt32(got.Period) != 60) || aws.ToString(got.Metric.Namespace) != aws.ToString(want.MetricStat.Metric.Namespace) || aws.ToString(got.Metric.MetricName) != aws.ToString(want.MetricStat.Metric.MetricName) {
		return false
	}
	if len(got.Metric.Dimensions) != len(want.MetricStat.Metric.Dimensions) {
		return false
	}
	for _, expected := range want.MetricStat.Metric.Dimensions {
		found := false
		for _, actual := range got.Metric.Dimensions {
			if aws.ToString(actual.Name) == aws.ToString(expected.Name) && aws.ToString(actual.Value) == aws.ToString(expected.Value) {
				found = true
				break
			}
		}
		if !found {
			return false
		}
	}
	return true
}

func (d *Deployer) deleteAutoScalingScalingPolicyIfExists(ctx context.Context, client asgScalingPolicyAPI, asgName string) error {
	out, err := client.DescribePolicies(ctx, &autoscaling.DescribePoliciesInput{
		AutoScalingGroupName: aws.String(asgName),
		PolicyNames:          []string{asgScalingPolicyName},
	})
	if err != nil {
		return fmt.Errorf("failed to describe ASG scaling policies: %w", err)
	}
	if len(out.ScalingPolicies) == 0 {
		d.state.ASGScalingPolicyPresent = false
		d.state.ASGScalingPolicyTargetKnown = true
		d.state.ASGScalingPolicyTargetValue = 0
		d.state.ASGScalingPolicySpecMatches = false
		return nil
	}

	_, err = client.DeletePolicy(ctx, &autoscaling.DeletePolicyInput{
		AutoScalingGroupName: aws.String(asgName),
		PolicyName:           aws.String(asgScalingPolicyName),
	})
	if err != nil {
		return fmt.Errorf("failed to delete ASG scaling policy %q: %w", asgScalingPolicyName, err)
	}
	d.state.ASGScalingPolicyPresent = false
	d.state.ASGScalingPolicyTargetKnown = true
	d.state.ASGScalingPolicyTargetValue = 0
	d.state.ASGScalingPolicySpecMatches = false
	return nil
}

func (d *Deployer) discoverServiceASGScalingPolicy(ctx context.Context) error {
	d.state.ASGScalingPolicyTargetKnown = false
	d.state.ASGScalingPolicyPresent = false
	d.state.ASGScalingPolicyTargetValue = 0
	d.state.ASGScalingPolicySpecMatches = false

	if d.state.AutoScalingGroupName == "" {
		return nil
	}

	auditClients, err := d.clientsForRegion()
	if err != nil {
		return err
	}

	out, err := auditClients.AutoScaling.DescribePolicies(ctx, &autoscaling.DescribePoliciesInput{
		AutoScalingGroupName: aws.String(d.state.AutoScalingGroupName),
		PolicyNames:          []string{asgScalingPolicyName},
	})
	if err != nil {
		return fmt.Errorf("failed to describe ASG scaling policy %q: %w", asgScalingPolicyName, err)
	}

	d.state.ASGScalingPolicyTargetKnown = true
	if len(out.ScalingPolicies) == 0 {
		return nil
	}

	pol := out.ScalingPolicies[0]
	d.state.ASGScalingPolicyPresent = true
	d.state.ASGScalingPolicySpecMatches = d.scalingPolicySpecMatches(pol)
	if pol.TargetTrackingConfiguration != nil && pol.TargetTrackingConfiguration.TargetValue != nil {
		d.state.ASGScalingPolicyTargetValue = aws.ToFloat64(pol.TargetTrackingConfiguration.TargetValue)
	}
	return nil
}
