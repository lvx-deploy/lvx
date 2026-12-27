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
	_ "embed"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"lvx-deploy/internal/awsapierr"

	awssdk "github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/autoscaling"
	"github.com/aws/aws-sdk-go-v2/service/elasticloadbalancingv2"
	"github.com/aws/aws-sdk-go-v2/service/ssm"
)

//go:embed scripts/auth_ack.sh.tmpl
var authAckShellTemplate string

var errAuthTargetsPending = errors.New("cutover target health checks are pending")

type authAckSSM interface {
	ssmSendAPI
	GetCommandInvocation(context.Context, *ssm.GetCommandInvocationInput, ...func(*ssm.Options)) (*ssm.GetCommandInvocationOutput, error)
}

type authAckTargets interface {
	DescribeTargetHealth(context.Context, *elasticloadbalancingv2.DescribeTargetHealthInput, ...func(*elasticloadbalancingv2.Options)) (*elasticloadbalancingv2.DescribeTargetHealthOutput, error)
}

// WaitForServiceAuthRevision verifies the policy actually loaded by every
// non-terminating instance. It returns an error when readiness is unknown.
func (p *Provider) WaitForServiceAuthRevision(ctx context.Context, serviceID, targetGroup string, revision int64) error {
	if p == nil || serviceID == "" || targetGroup == "" || revision <= 0 {
		return fmt.Errorf("invalid auth acknowledgement request")
	}
	asg := p.autoscalingClient
	if asg == nil {
		asg = autoscaling.NewFromConfig(p.config, func(o *autoscaling.Options) { o.Region = p.Region() })
	}
	client := ssm.NewFromConfig(p.config, func(o *ssm.Options) { o.Region = p.Region() })
	elb := p.elbv2Client
	if elb == nil {
		elb = elasticloadbalancingv2.NewFromConfig(p.config, func(o *elasticloadbalancingv2.Options) { o.Region = p.Region() })
	}
	return waitForServiceAuthRevision(ctx, p, asg, elb, client, serviceID, targetGroup, revision, 3*time.Second)
}

func waitForServiceAuthRevision(ctx context.Context, src authReloadStateSource, asg asgDescribeAPI, targets authAckTargets, client authAckSSM, serviceID, targetGroup string, revision int64, pollInterval time.Duration) error {
	if src == nil || asg == nil || targets == nil || client == nil || serviceID == "" || targetGroup == "" || revision <= 0 || pollInterval <= 0 {
		return fmt.Errorf("invalid auth acknowledgement request")
	}
	name := src.serviceASGName(serviceID)
	if name == "" {
		return fmt.Errorf("service %s has no auto-scaling group", serviceID)
	}
	ids, err := listAuthAckInstanceIDs(ctx, asg, name)
	if err != nil {
		return fmt.Errorf("list instances for auth acknowledgement: %w", err)
	}
	if len(ids) == 0 {
		return fmt.Errorf("service %s has no instances to acknowledge auth policy", serviceID)
	}
	slices.Sort(ids)
	ctx, cancel := context.WithTimeout(ctx, 3*time.Minute)
	defer cancel()
	for {
		err := validateAuthTargets(ctx, targets, targetGroup, ids)
		if err == nil {
			break
		}
		if !errors.Is(err, errAuthTargetsPending) {
			return err
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("wait for cutover target health: %w", ctx.Err())
		case <-time.After(pollInterval):
		}
	}
	for start := 0; start < len(ids); start += 50 {
		end := min(start+50, len(ids))
		// This command reads only the local policy revision, never key material.
		script := fmt.Sprintf(authAckShellTemplate, revision)
		result, err := client.SendCommand(ctx, &ssm.SendCommandInput{
			DocumentName: awssdk.String("AWS-RunShellScript"), InstanceIds: ids[start:end],
			Parameters: map[string][]string{"commands": {script}},
			Comment:    awssdk.String("Verify lvx-auth policy revision before endpoint cutover"),
		})
		if err != nil {
			return fmt.Errorf("send auth acknowledgement: %w", err)
		}
		if result == nil || result.Command == nil || awssdk.ToString(result.Command.CommandId) == "" {
			return fmt.Errorf("auth acknowledgement returned no command ID")
		}
		commandID := awssdk.ToString(result.Command.CommandId)
		for _, instanceID := range ids[start:end] {
			if err := waitForAuthInvocation(ctx, client, commandID, instanceID, pollInterval); err != nil {
				return err
			}
		}
	}
	current, err := listAuthAckInstanceIDs(ctx, asg, name)
	if err != nil {
		return fmt.Errorf("recheck instances for auth acknowledgement: %w", err)
	}
	slices.Sort(current)
	if !slices.Equal(ids, current) {
		return fmt.Errorf("service %s instances changed during auth acknowledgement", serviceID)
	}
	return validateAuthTargets(ctx, targets, targetGroup, ids)
}

func validateAuthTargets(ctx context.Context, targets authAckTargets, targetGroup string, ids []string) error {
	out, err := targets.DescribeTargetHealth(ctx, &elasticloadbalancingv2.DescribeTargetHealthInput{TargetGroupArn: awssdk.String(targetGroup)})
	if err != nil {
		return fmt.Errorf("check cutover target health: %w", err)
	}
	if out == nil || len(out.TargetHealthDescriptions) == 0 {
		return fmt.Errorf("cutover target group has no registered targets")
	}
	for _, target := range out.TargetHealthDescriptions {
		if target.Target == nil || !slices.Contains(ids, awssdk.ToString(target.Target.Id)) || target.TargetHealth == nil {
			return fmt.Errorf("cutover target group contains an unacknowledged or unhealthy target")
		}
		switch string(target.TargetHealth.State) {
		case "healthy":
		case "initial", "unused":
			return errAuthTargetsPending
		default:
			return fmt.Errorf("cutover target group contains an unacknowledged or unhealthy target")
		}
	}
	return nil
}

// Unlike the best-effort reload, a cutover must not ignore an instance that
// may still be draining connections from the target group.
func listAuthAckInstanceIDs(ctx context.Context, client asgDescribeAPI, name string) ([]string, error) {
	out, err := client.DescribeAutoScalingGroups(ctx, &autoscaling.DescribeAutoScalingGroupsInput{AutoScalingGroupNames: []string{name}})
	if err != nil {
		return nil, err
	}
	if out == nil || len(out.AutoScalingGroups) != 1 {
		return nil, fmt.Errorf("auto-scaling group %s is unavailable", name)
	}
	ids := make([]string, 0, len(out.AutoScalingGroups[0].Instances))
	seen := make(map[string]bool)
	for _, instance := range out.AutoScalingGroups[0].Instances {
		id := awssdk.ToString(instance.InstanceId)
		if id == "" || seen[id] {
			return nil, fmt.Errorf("invalid auto-scaling instance identity")
		}
		if strings.Contains(strings.ToLower(string(instance.LifecycleState)), "terminat") {
			return nil, fmt.Errorf("instance %s is terminating; retry cutover after it drains", id)
		}
		seen[id] = true
		ids = append(ids, id)
	}
	return ids, nil
}

func waitForAuthInvocation(ctx context.Context, client authAckSSM, commandID, instanceID string, interval time.Duration) error {
	for {
		result, err := client.GetCommandInvocation(ctx, &ssm.GetCommandInvocationInput{CommandId: awssdk.String(commandID), InstanceId: awssdk.String(instanceID)})
		if err != nil && !awsapierr.HasCode(err, "InvocationDoesNotExist") {
			return fmt.Errorf("read auth acknowledgement for %s: %w", instanceID, err)
		}
		if err == nil && result != nil {
			switch string(result.Status) {
			case "Success":
				return nil
			case "Cancelled", "TimedOut", "Failed", "Cancelling":
				return fmt.Errorf("auth acknowledgement failed for %s: %s", instanceID, result.Status)
			}
		}
		timer := time.NewTimer(interval)
		select {
		case <-ctx.Done():
			timer.Stop()
			return fmt.Errorf("auth acknowledgement for %s: %w", instanceID, ctx.Err())
		case <-timer.C:
		}
	}
}
