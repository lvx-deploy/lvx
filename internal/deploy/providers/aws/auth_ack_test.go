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
	"errors"
	"strings"
	"testing"
	"time"

	awssdk "github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/autoscaling"
	asgtypes "github.com/aws/aws-sdk-go-v2/service/autoscaling/types"
	"github.com/aws/aws-sdk-go-v2/service/elasticloadbalancingv2"
	elbtypes "github.com/aws/aws-sdk-go-v2/service/elasticloadbalancingv2/types"
	"github.com/aws/aws-sdk-go-v2/service/ssm"
	ssmtypes "github.com/aws/aws-sdk-go-v2/service/ssm/types"
)

type fakeAuthAck struct {
	commands []*ssm.SendCommandInput
	statuses map[string]ssmtypes.CommandInvocationStatus
	sendErr  error
}

type fakeAuthTargets struct {
	ids    []string
	health elbtypes.TargetHealthStateEnum
}

type recoveringAuthTargets struct{ calls int }

func (f *recoveringAuthTargets) DescribeTargetHealth(ctx context.Context, in *elasticloadbalancingv2.DescribeTargetHealthInput, opts ...func(*elasticloadbalancingv2.Options)) (*elasticloadbalancingv2.DescribeTargetHealthOutput, error) {
	f.calls++
	health := elbtypes.TargetHealthStateEnumInitial
	if f.calls > 2 {
		health = elbtypes.TargetHealthStateEnumHealthy
	}
	return (fakeAuthTargets{ids: []string{"i-a"}, health: health}).DescribeTargetHealth(ctx, in, opts...)
}

func TestAuthAcknowledgementWaitsForTargetHealthAfterRouteCreation(t *testing.T) {
	asg := &fakeASGDescribe{groups: map[string][]string{"lvx-prj-test-srv-1": {"i-a"}}}
	f := &fakeAuthAck{statuses: map[string]ssmtypes.CommandInvocationStatus{"i-a": ssmtypes.CommandInvocationStatusSuccess}}
	targets := &recoveringAuthTargets{}
	if err := waitForServiceAuthRevision(context.Background(), fakeASGNameSrc{}, asg, targets, f, "srv-1", "tg", 42, time.Millisecond); err != nil {
		t.Fatal(err)
	}
	if targets.calls < 4 || len(f.commands) != 1 {
		t.Fatalf("target checks=%d, commands=%d", targets.calls, len(f.commands))
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Millisecond)
	defer cancel()
	if err := waitForServiceAuthRevision(ctx, fakeASGNameSrc{}, asg, fakeAuthTargets{ids: []string{"i-a"}, health: elbtypes.TargetHealthStateEnumUnused}, f, "srv-1", "tg", 42, time.Millisecond); err == nil {
		t.Fatal("permanently unused target must block cutover")
	}
}

func (f fakeAuthTargets) DescribeTargetHealth(_ context.Context, _ *elasticloadbalancingv2.DescribeTargetHealthInput, _ ...func(*elasticloadbalancingv2.Options)) (*elasticloadbalancingv2.DescribeTargetHealthOutput, error) {
	out := &elasticloadbalancingv2.DescribeTargetHealthOutput{}
	for _, id := range f.ids {
		out.TargetHealthDescriptions = append(out.TargetHealthDescriptions, elbtypes.TargetHealthDescription{Target: &elbtypes.TargetDescription{Id: awssdk.String(id)}, TargetHealth: &elbtypes.TargetHealth{State: f.health}})
	}
	return out, nil
}

type changingAuthASG struct{ calls int }

func (f *changingAuthASG) DescribeAutoScalingGroups(_ context.Context, _ *autoscaling.DescribeAutoScalingGroupsInput, _ ...func(*autoscaling.Options)) (*autoscaling.DescribeAutoScalingGroupsOutput, error) {
	f.calls++
	id := "i-a"
	if f.calls > 1 {
		id = "i-b"
	}
	return &autoscaling.DescribeAutoScalingGroupsOutput{AutoScalingGroups: []asgtypes.AutoScalingGroup{{Instances: []asgtypes.Instance{{InstanceId: awssdk.String(id), LifecycleState: asgtypes.LifecycleStateInService}}}}}, nil
}

type terminatingAuthASG struct{}

func (terminatingAuthASG) DescribeAutoScalingGroups(_ context.Context, _ *autoscaling.DescribeAutoScalingGroupsInput, _ ...func(*autoscaling.Options)) (*autoscaling.DescribeAutoScalingGroupsOutput, error) {
	return &autoscaling.DescribeAutoScalingGroupsOutput{AutoScalingGroups: []asgtypes.AutoScalingGroup{{Instances: []asgtypes.Instance{{InstanceId: awssdk.String("i-a"), LifecycleState: asgtypes.LifecycleStateTerminating}}}}}, nil
}

func (f *fakeAuthAck) SendCommand(_ context.Context, in *ssm.SendCommandInput, _ ...func(*ssm.Options)) (*ssm.SendCommandOutput, error) {
	if f.sendErr != nil {
		return nil, f.sendErr
	}
	f.commands = append(f.commands, in)
	return &ssm.SendCommandOutput{Command: &ssmtypes.Command{CommandId: awssdk.String("command")}}, nil
}

func (f *fakeAuthAck) GetCommandInvocation(_ context.Context, in *ssm.GetCommandInvocationInput, _ ...func(*ssm.Options)) (*ssm.GetCommandInvocationOutput, error) {
	return &ssm.GetCommandInvocationOutput{Status: f.statuses[awssdk.ToString(in.InstanceId)]}, nil
}

func TestAuthAcknowledgementRequiresEveryInstance(t *testing.T) {
	asg := &fakeASGDescribe{groups: map[string][]string{"lvx-prj-test-srv-1": {"i-a", "i-b"}}}
	f := &fakeAuthAck{statuses: map[string]ssmtypes.CommandInvocationStatus{"i-a": ssmtypes.CommandInvocationStatusSuccess, "i-b": ssmtypes.CommandInvocationStatusSuccess}}
	if err := waitForServiceAuthRevision(context.Background(), fakeASGNameSrc{}, asg, fakeAuthTargets{ids: []string{"i-a", "i-b"}, health: elbtypes.TargetHealthStateEnumHealthy}, f, "srv-1", "tg", 42, time.Millisecond); err != nil {
		t.Fatal(err)
	}
	if len(f.commands) != 1 || len(f.commands[0].InstanceIds) != 2 || !strings.Contains(f.commands[0].Parameters["commands"][0], `== 42`) {
		t.Fatalf("unexpected acknowledgement command: %+v", f.commands)
	}
	f.statuses["i-b"] = ssmtypes.CommandInvocationStatusFailed
	if err := waitForServiceAuthRevision(context.Background(), fakeASGNameSrc{}, asg, fakeAuthTargets{ids: []string{"i-a", "i-b"}, health: elbtypes.TargetHealthStateEnumHealthy}, f, "srv-1", "tg", 42, time.Millisecond); err == nil {
		t.Fatal("a failed instance must block cutover")
	}
}

func TestAuthAcknowledgementFailsClosed(t *testing.T) {
	initial := &fakeASGDescribe{groups: map[string][]string{"lvx-prj-test-srv-1": {"i-a"}}}
	f := &fakeAuthAck{sendErr: errors.New("denied")}
	if err := waitForServiceAuthRevision(context.Background(), fakeASGNameSrc{}, initial, fakeAuthTargets{ids: []string{"i-a"}, health: elbtypes.TargetHealthStateEnumHealthy}, f, "srv-1", "tg", 42, time.Millisecond); err == nil {
		t.Fatal("expected send failure")
	}
	f.sendErr = nil
	f.statuses = map[string]ssmtypes.CommandInvocationStatus{"i-a": ssmtypes.CommandInvocationStatusInProgress}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Millisecond)
	defer cancel()
	if err := waitForServiceAuthRevision(ctx, fakeASGNameSrc{}, initial, fakeAuthTargets{ids: []string{"i-a"}, health: elbtypes.TargetHealthStateEnumHealthy}, f, "srv-1", "tg", 42, time.Millisecond); err == nil {
		t.Fatal("expected timeout")
	}
	empty := &fakeASGDescribe{groups: map[string][]string{}}
	if err := waitForServiceAuthRevision(context.Background(), fakeASGNameSrc{}, empty, fakeAuthTargets{}, f, "srv-1", "tg", 42, time.Millisecond); err == nil {
		t.Fatal("expected missing instances failure")
	}
}

func TestAuthAcknowledgementRejectsInstanceChurn(t *testing.T) {
	f := &fakeAuthAck{statuses: map[string]ssmtypes.CommandInvocationStatus{"i-a": ssmtypes.CommandInvocationStatusSuccess}}
	if err := waitForServiceAuthRevision(context.Background(), fakeASGNameSrc{}, &changingAuthASG{}, fakeAuthTargets{ids: []string{"i-a"}, health: elbtypes.TargetHealthStateEnumHealthy}, f, "srv-1", "tg", 42, time.Millisecond); err == nil {
		t.Fatal("instance changes must prevent cutover")
	}
}

func TestAuthAcknowledgementRejectsDrainingInstances(t *testing.T) {
	f := &fakeAuthAck{statuses: map[string]ssmtypes.CommandInvocationStatus{"i-a": ssmtypes.CommandInvocationStatusSuccess}}
	if err := waitForServiceAuthRevision(context.Background(), fakeASGNameSrc{}, terminatingAuthASG{}, fakeAuthTargets{}, f, "srv-1", "tg", 42, time.Millisecond); err == nil {
		t.Fatal("a terminating instance must prevent cutover")
	}
	if len(f.commands) != 0 {
		t.Fatal("must not dispatch acknowledgement while an instance is terminating")
	}
}

func TestAuthAcknowledgementRejectsUnhealthyOrUnknownTargets(t *testing.T) {
	asg := &fakeASGDescribe{groups: map[string][]string{"lvx-prj-test-srv-1": {"i-a"}}}
	f := &fakeAuthAck{statuses: map[string]ssmtypes.CommandInvocationStatus{"i-a": ssmtypes.CommandInvocationStatusSuccess}}
	for _, targets := range []fakeAuthTargets{
		{ids: []string{"i-a"}, health: elbtypes.TargetHealthStateEnumUnhealthy},
		{ids: []string{"i-other"}, health: elbtypes.TargetHealthStateEnumHealthy},
		{},
	} {
		if err := waitForServiceAuthRevision(context.Background(), fakeASGNameSrc{}, asg, targets, f, "srv-1", "tg", 42, time.Millisecond); err == nil {
			t.Fatal("unhealthy, unknown, or absent target must prevent cutover")
		}
	}
}
