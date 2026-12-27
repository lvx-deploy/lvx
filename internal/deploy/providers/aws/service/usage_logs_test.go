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
	"errors"
	"net/url"
	"reflect"
	"strings"
	"testing"

	"lvx-deploy/internal/defaults"
	"lvx-deploy/internal/types"
	"lvx-deploy/internal/types/plan"
	"lvx-deploy/internal/types/state"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/cloudwatchlogs"
	cwtypes "github.com/aws/aws-sdk-go-v2/service/cloudwatchlogs/types"
)

const (
	testServiceLogGroup = "/lvx-deploy/prj-test/service/srv-1"
	testUsageLogGroup   = "/lvx-deploy/prj-test/service/srv-1/usage"
)

// fakeLogsClient is an in-memory CloudWatch Logs recording every call.
type fakeLogsClient struct {
	groups map[string]int32 // name -> retention days (0 = never expires)
	calls  []string
	tags   map[string]map[string]string
}

func newFakeLogsClient(groups map[string]int32) *fakeLogsClient {
	if groups == nil {
		groups = map[string]int32{}
	}
	return &fakeLogsClient{groups: groups, tags: map[string]map[string]string{}}
}

func (f *fakeLogsClient) CreateLogGroup(_ context.Context, in *cloudwatchlogs.CreateLogGroupInput, _ ...func(*cloudwatchlogs.Options)) (*cloudwatchlogs.CreateLogGroupOutput, error) {
	name := aws.ToString(in.LogGroupName)
	f.calls = append(f.calls, "CreateLogGroup "+name)
	if _, ok := f.groups[name]; ok {
		return nil, &cwtypes.ResourceAlreadyExistsException{}
	}
	f.groups[name] = 0
	f.tags[name] = in.Tags
	return &cloudwatchlogs.CreateLogGroupOutput{}, nil
}

func (f *fakeLogsClient) PutRetentionPolicy(_ context.Context, in *cloudwatchlogs.PutRetentionPolicyInput, _ ...func(*cloudwatchlogs.Options)) (*cloudwatchlogs.PutRetentionPolicyOutput, error) {
	name := aws.ToString(in.LogGroupName)
	f.calls = append(f.calls, "PutRetentionPolicy "+name)
	if _, ok := f.groups[name]; !ok {
		return nil, &cwtypes.ResourceNotFoundException{}
	}
	f.groups[name] = aws.ToInt32(in.RetentionInDays)
	return &cloudwatchlogs.PutRetentionPolicyOutput{}, nil
}

func (f *fakeLogsClient) DescribeLogGroups(_ context.Context, in *cloudwatchlogs.DescribeLogGroupsInput, _ ...func(*cloudwatchlogs.Options)) (*cloudwatchlogs.DescribeLogGroupsOutput, error) {
	prefix := aws.ToString(in.LogGroupNamePrefix)
	f.calls = append(f.calls, "DescribeLogGroups "+prefix)
	out := &cloudwatchlogs.DescribeLogGroupsOutput{}
	for name, days := range f.groups {
		if !strings.HasPrefix(name, prefix) {
			continue
		}
		g := cwtypes.LogGroup{LogGroupName: aws.String(name), Arn: aws.String("arn:aws:logs:us-west-2:123:log-group:" + name + ":*")}
		if days > 0 {
			g.RetentionInDays = aws.Int32(days)
		}
		out.LogGroups = append(out.LogGroups, g)
	}
	return out, nil
}

func (f *fakeLogsClient) DeleteLogGroup(_ context.Context, in *cloudwatchlogs.DeleteLogGroupInput, _ ...func(*cloudwatchlogs.Options)) (*cloudwatchlogs.DeleteLogGroupOutput, error) {
	name := aws.ToString(in.LogGroupName)
	f.calls = append(f.calls, "DeleteLogGroup "+name)
	if _, ok := f.groups[name]; !ok {
		return nil, &cwtypes.ResourceNotFoundException{}
	}
	delete(f.groups, name)
	return &cloudwatchlogs.DeleteLogGroupOutput{}, nil
}

func (f *fakeLogsClient) TagResource(_ context.Context, in *cloudwatchlogs.TagResourceInput, _ ...func(*cloudwatchlogs.Options)) (*cloudwatchlogs.TagResourceOutput, error) {
	f.calls = append(f.calls, "TagResource "+aws.ToString(in.ResourceArn))
	return &cloudwatchlogs.TagResourceOutput{}, nil
}

func (f *fakeLogsClient) called(prefix string) int {
	n := 0
	for _, c := range f.calls {
		if strings.HasPrefix(c, prefix) {
			n++
		}
	}
	return n
}

func usageLogsDeployer(fake LogMutationAPI, logging plan.ServiceLogging) *Deployer {
	d := NewDeployer(fakeProvider{}, types.Service{
		ID:   "srv-1",
		Plan: types.ServiceConfig{Logging: logging},
	}, nil)
	d.state.Region = "us-west-2"
	auditFake := &fakeClients{}
	d.clientFactory = func(string) (Clients, error) {
		return Clients{EC2: auditFake, ELBV2: auditFake, IAM: auditFake, AutoScaling: auditFake, Logs: fake, LogMutation: fake, S3: auditFake}, nil
	}
	return d
}

func enabledLogging(days int) plan.ServiceLogging {
	on := true
	return plan.ServiceLogging{Usage: plan.UsageLogging{Enabled: &on, RetentionDays: days}}
}

func disabledLogging(days int) plan.ServiceLogging {
	off := false
	return plan.ServiceLogging{Usage: plan.UsageLogging{Enabled: &off, RetentionDays: days}}
}

func TestUsageLogGroupNameIsSeparateFromServiceLogGroup(t *testing.T) {
	if got := defaults.CloudWatchServiceUsageLogGroup("prj-test", "srv-1"); got != testUsageLogGroup {
		t.Fatalf("usage group = %q, want %q", got, testUsageLogGroup)
	}
	if got := defaults.CloudWatchServiceLogGroup("prj-test", "srv-1"); got != testServiceLogGroup {
		t.Fatalf("service group = %q, want %q", got, testServiceLogGroup)
	}
}

func TestReconcileUsageLogGroup_CreatesWithRetentionAndTags(t *testing.T) {
	fake := newFakeLogsClient(nil)
	d := usageLogsDeployer(fake, enabledLogging(30))

	if err := d.reconcileUsageLogGroup(context.Background()); err != nil {
		t.Fatalf("reconcile: %v", err)
	}
	if days, ok := fake.groups[testUsageLogGroup]; !ok || days != 30 {
		t.Fatalf("groups = %v, want usage group with 30 days", fake.groups)
	}
	if _, ok := fake.groups[testServiceLogGroup]; ok {
		t.Fatal("usage reconcile must not create the operational log group")
	}
	var sawUsageResource bool
	for _, v := range fake.tags[testUsageLogGroup] {
		if v == "usage_log_group" {
			sawUsageResource = true
		}
	}
	if !sawUsageResource {
		t.Fatalf("usage group tags = %v, want resource tag usage_log_group", fake.tags[testUsageLogGroup])
	}
	if d.state.UsageLogGroupName != testUsageLogGroup || d.state.UsageLogRetentionDays != 30 {
		t.Fatalf("state = %q/%d", d.state.UsageLogGroupName, d.state.UsageLogRetentionDays)
	}
}

func TestReconcileUsageLogGroup_DefaultRetention(t *testing.T) {
	fake := newFakeLogsClient(nil)
	// Zero-value logging means enabled with the default 7 days.
	d := usageLogsDeployer(fake, plan.ServiceLogging{})

	if err := d.reconcileUsageLogGroup(context.Background()); err != nil {
		t.Fatalf("reconcile: %v", err)
	}
	if got := fake.groups[testUsageLogGroup]; got != plan.DefaultUsageLogRetentionDays {
		t.Fatalf("retention = %d, want %d", got, plan.DefaultUsageLogRetentionDays)
	}
}

func TestReconcileUsageLogGroup_RetentionChangeUpdatesInPlace(t *testing.T) {
	fake := newFakeLogsClient(map[string]int32{testUsageLogGroup: 7})
	d := usageLogsDeployer(fake, enabledLogging(30))
	d.state.UsageLogGroupName = testUsageLogGroup

	if err := d.reconcileUsageLogGroup(context.Background()); err != nil {
		t.Fatalf("reconcile: %v", err)
	}
	if got := fake.groups[testUsageLogGroup]; got != 30 {
		t.Fatalf("retention = %d, want 30", got)
	}
	if fake.called("DeleteLogGroup") != 0 {
		t.Fatalf("retention change must not replace the group: %v", fake.calls)
	}
}

func TestReconcileUsageLogGroup_IdempotentRerun(t *testing.T) {
	fake := newFakeLogsClient(nil)
	d := usageLogsDeployer(fake, enabledLogging(14))

	if err := d.reconcileUsageLogGroup(context.Background()); err != nil {
		t.Fatalf("first reconcile: %v", err)
	}
	if err := d.discoverUsageLogGroup(context.Background()); err != nil {
		t.Fatalf("discover: %v", err)
	}
	if !d.usageLogsOK() {
		t.Fatal("expected audit to report the usage log group ready after reconcile")
	}
	if err := d.reconcileUsageLogGroup(context.Background()); err != nil {
		t.Fatalf("second reconcile: %v", err)
	}
	if len(fake.groups) != 1 || fake.groups[testUsageLogGroup] != 14 {
		t.Fatalf("groups = %v", fake.groups)
	}
}

func TestReconcileUsageLogGroup_RecreatesWhenHintIsStale(t *testing.T) {
	fake := newFakeLogsClient(nil)
	d := usageLogsDeployer(fake, enabledLogging(7))
	d.state.UsageLogGroupName = testUsageLogGroup // journal hint, group deleted out of band

	if err := d.reconcileUsageLogGroup(context.Background()); err != nil {
		t.Fatalf("reconcile: %v", err)
	}
	if got := fake.groups[testUsageLogGroup]; got != 7 {
		t.Fatalf("groups = %v, want recreated with 7 days", fake.groups)
	}
}

func TestReconcileUsageLogGroup_DisabledWithoutGroupMakesNoCalls(t *testing.T) {
	d := usageLogsDeployer(nil, disabledLogging(7))
	d.clientFactory = func(string) (Clients, error) {
		t.Fatal("disabled usage logging without an existing group must not construct clients")
		return Clients{}, errors.New("unexpected")
	}

	if err := d.reconcileUsageLogGroup(context.Background()); err != nil {
		t.Fatalf("reconcile: %v", err)
	}
	if d.state.UsageLogGroupName != "" {
		t.Fatalf("state group = %q, want empty", d.state.UsageLogGroupName)
	}
}

func TestReconcileUsageLogGroup_DisabledKeepsExistingGroup(t *testing.T) {
	fake := newFakeLogsClient(map[string]int32{
		testServiceLogGroup: 7,
		testUsageLogGroup:   7,
	})
	d := usageLogsDeployer(fake, disabledLogging(30))
	d.state.UsageLogGroupName = testUsageLogGroup

	if err := d.reconcileUsageLogGroup(context.Background()); err != nil {
		t.Fatalf("reconcile: %v", err)
	}
	if fake.called("DeleteLogGroup") != 0 || fake.called("CreateLogGroup") != 0 {
		t.Fatalf("disable must neither create nor delete: %v", fake.calls)
	}
	if got := fake.groups[testUsageLogGroup]; got != 30 {
		t.Fatalf("usage retention = %d, want existing group aligned to 30", got)
	}
	if got := fake.groups[testServiceLogGroup]; got != 7 {
		t.Fatalf("operational log group must be untouched, retention = %d", got)
	}
}

func TestReconcileUsageLogGroup_PropagatesErrors(t *testing.T) {
	fake := &failingLogsClient{err: errors.New("boom")}
	d := usageLogsDeployer(fake, enabledLogging(7))
	err := d.reconcileUsageLogGroup(context.Background())
	if err == nil || !strings.Contains(err.Error(), testUsageLogGroup) {
		t.Fatalf("err = %v, want one naming the usage group", err)
	}
}

type failingLogsClient struct{ err error }

func (f *failingLogsClient) TagResource(context.Context, *cloudwatchlogs.TagResourceInput, ...func(*cloudwatchlogs.Options)) (*cloudwatchlogs.TagResourceOutput, error) {
	return nil, f.err
}

func (f *failingLogsClient) CreateLogGroup(context.Context, *cloudwatchlogs.CreateLogGroupInput, ...func(*cloudwatchlogs.Options)) (*cloudwatchlogs.CreateLogGroupOutput, error) {
	return nil, f.err
}

func (f *failingLogsClient) PutRetentionPolicy(context.Context, *cloudwatchlogs.PutRetentionPolicyInput, ...func(*cloudwatchlogs.Options)) (*cloudwatchlogs.PutRetentionPolicyOutput, error) {
	return nil, f.err
}

func (f *failingLogsClient) DescribeLogGroups(context.Context, *cloudwatchlogs.DescribeLogGroupsInput, ...func(*cloudwatchlogs.Options)) (*cloudwatchlogs.DescribeLogGroupsOutput, error) {
	return nil, f.err
}

func (f *failingLogsClient) DeleteLogGroup(context.Context, *cloudwatchlogs.DeleteLogGroupInput, ...func(*cloudwatchlogs.Options)) (*cloudwatchlogs.DeleteLogGroupOutput, error) {
	return nil, f.err
}

func TestDiscoverUsageLogGroup(t *testing.T) {
	t.Run("matches the exact usage group, not its operational sibling", func(t *testing.T) {
		fake := newFakeLogsClient(map[string]int32{testServiceLogGroup: 7, testUsageLogGroup: 14})
		d := usageLogsDeployer(fake, enabledLogging(14))
		if err := d.discoverUsageLogGroup(context.Background()); err != nil {
			t.Fatalf("discover: %v", err)
		}
		if d.state.UsageLogGroupName != testUsageLogGroup || d.state.UsageLogRetentionDays != 14 {
			t.Fatalf("state = %q/%d", d.state.UsageLogGroupName, d.state.UsageLogRetentionDays)
		}
	})
	t.Run("only the operational group exists", func(t *testing.T) {
		fake := newFakeLogsClient(map[string]int32{testServiceLogGroup: 7})
		d := usageLogsDeployer(fake, enabledLogging(7))
		d.state.UsageLogGroupName = testUsageLogGroup // stale hint
		if err := d.discoverUsageLogGroup(context.Background()); err != nil {
			t.Fatalf("discover: %v", err)
		}
		if d.state.UsageLogGroupName != "" {
			t.Fatalf("group = %q, want cleared", d.state.UsageLogGroupName)
		}
	})
	t.Run("never-expire retention is observed as zero", func(t *testing.T) {
		fake := newFakeLogsClient(map[string]int32{testUsageLogGroup: 0})
		d := usageLogsDeployer(fake, enabledLogging(7))
		if err := d.discoverUsageLogGroup(context.Background()); err != nil {
			t.Fatalf("discover: %v", err)
		}
		if d.state.UsageLogRetentionDays != 0 || d.usageLogsOK() {
			t.Fatalf("retention = %d ok = %v, want drift", d.state.UsageLogRetentionDays, d.usageLogsOK())
		}
	})
}

func TestUsageLogsOK(t *testing.T) {
	tests := []struct {
		name    string
		logging plan.ServiceLogging
		group   string
		days    int32
		want    bool
	}{
		{"enabled, no group", enabledLogging(7), "", 0, false},
		{"enabled, matching group", enabledLogging(7), testUsageLogGroup, 7, true},
		{"enabled, retention drift", enabledLogging(30), testUsageLogGroup, 7, false},
		{"default logging, no group", plan.ServiceLogging{}, "", 0, false},
		{"disabled, no group", disabledLogging(7), "", 0, true},
		{"disabled, kept group matching", disabledLogging(7), testUsageLogGroup, 7, true},
		{"disabled, kept group drift", disabledLogging(14), testUsageLogGroup, 7, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			d := usageLogsDeployer(nil, tt.logging)
			d.state.UsageLogGroupName = tt.group
			d.state.UsageLogRetentionDays = tt.days
			if got := d.usageLogsOK(); got != tt.want {
				t.Fatalf("usageLogsOK = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestDeleteServiceLogGroup_RemovesUsageAndOperationalGroups(t *testing.T) {
	fake := newFakeLogsClient(map[string]int32{testServiceLogGroup: 7, testUsageLogGroup: 7})
	d := usageLogsDeployer(fake, disabledLogging(7)) // disabled services still clean up a kept group
	d.state.LogGroupName = testServiceLogGroup
	d.state.UsageLogGroupName = testUsageLogGroup

	if err := d.deleteServiceLogGroup(context.Background()); err != nil {
		t.Fatalf("delete: %v", err)
	}
	if len(fake.groups) != 0 {
		t.Fatalf("groups left behind: %v", fake.groups)
	}
	if d.state.LogGroupName != "" || d.state.UsageLogGroupName != "" {
		t.Fatalf("state not cleared: %q / %q", d.state.LogGroupName, d.state.UsageLogGroupName)
	}
}

func TestDeleteServiceLogGroup_ToleratesMissingUsageGroup(t *testing.T) {
	fake := newFakeLogsClient(map[string]int32{testServiceLogGroup: 7})
	d := usageLogsDeployer(fake, enabledLogging(7))
	d.state.LogGroupName = testServiceLogGroup

	if err := d.deleteServiceLogGroup(context.Background()); err != nil {
		t.Fatalf("delete: %v", err)
	}
	if len(fake.groups) != 0 {
		t.Fatalf("groups left behind: %v", fake.groups)
	}
}

func TestUsageLogsReadiness(t *testing.T) {
	ready := buildServiceStepReadiness(ObservedServiceState{UsageLogsOK: true})
	if !ready[types.StepAWSServiceUsageLogsReconcile] {
		t.Fatal("expected usage step ready when the group matches the plan")
	}
	ready = buildServiceStepReadiness(ObservedServiceState{})
	if ready[types.StepAWSServiceUsageLogsReconcile] {
		t.Fatal("expected usage step to run when the group does not match the plan")
	}
	if ready[types.StepAWSServiceDeployComplete] {
		t.Fatal("deploy complete must wait for the usage step")
	}
}

func TestUsageLogsReadiness_LogsDeleteWaitsForUsageGroup(t *testing.T) {
	obs := ObservedServiceState{UsageLogGroup: state.AWSDeployResource{Name: testUsageLogGroup}}
	if buildServiceStepReadiness(obs)[types.StepAWSServiceLogsDelete] {
		t.Fatal("logs delete must still run while the usage group exists")
	}
	if !buildServiceStepReadiness(ObservedServiceState{})[types.StepAWSServiceLogsDelete] {
		t.Fatal("logs delete should be satisfied when both groups are gone")
	}
}

func TestUsageLogsStepRegisteredEverywhere(t *testing.T) {
	key := types.StepAWSServiceUsageLogsReconcile

	var order []string
	for _, step := range NewDeployer(fakeProvider{}, types.Service{ID: "srv-1"}, nil).deploySteps(nil) {
		order = append(order, step.key)
	}
	var want []string
	for _, k := range types.AWSServiceDeployStepOrder {
		if k != types.StepAWSServiceDeployStart && k != types.StepAWSServiceDeployComplete {
			want = append(want, k)
		}
	}
	if !reflect.DeepEqual(order, want) {
		t.Fatalf("deploySteps order = %v\nstep order constant = %v", order, want)
	}

	idx := func(keys []string, k string) int {
		for i, v := range keys {
			if v == k {
				return i
			}
		}
		return -1
	}
	if idx(order, key) != idx(order, types.StepAWSServiceLogsCreate)+1 {
		t.Fatalf("usage step must directly follow logs.create: %v", order)
	}
	if _, ok := types.ServiceStepMetadata[key]; !ok {
		t.Fatal("missing step metadata")
	}
	if types.ServiceStepDisplayName[key] == "" || types.ServiceStepUpdateDisplayName[key] == "" {
		t.Fatal("missing display names")
	}
	if _, ok := buildServiceStepReadiness(ObservedServiceState{})[key]; !ok {
		t.Fatal("missing audit readiness entry")
	}
}

func TestBuildServiceCloudWatchLogsPolicy_UsageGroup(t *testing.T) {
	doc := buildServiceCloudWatchLogsPolicy("prj-1", "srv-1")
	usageGroup := defaults.CloudWatchServiceUsageLogGroup("prj-1", "srv-1")
	for _, arn := range []string{
		"arn:aws:logs:*:*:log-group:" + usageGroup,
		"arn:aws:logs:*:*:log-group:" + usageGroup + ":*",
	} {
		if !strings.Contains(doc, arn) {
			t.Fatalf("policy missing %q:\n%s", arn, doc)
		}
	}

	// The usage statement must not allow CreateLogGroup (the deploy step owns the group).
	_, usageStmt, ok := strings.Cut(doc, `"Action"`) // skip the operational statement's key
	if !ok {
		t.Fatalf("unexpected policy shape:\n%s", doc)
	}
	_, usageStmt, ok = strings.Cut(usageStmt, `"Action"`)
	if !ok {
		t.Fatalf("expected a second statement for the usage group:\n%s", doc)
	}
	if strings.Contains(usageStmt, "logs:CreateLogGroup") {
		t.Fatalf("usage statement must not grant logs:CreateLogGroup:\n%s", usageStmt)
	}
	for _, action := range []string{"logs:CreateLogStream", "logs:PutLogEvents"} {
		if !strings.Contains(usageStmt, action) {
			t.Fatalf("usage statement missing %s:\n%s", action, usageStmt)
		}
	}
}

func TestPolicyDocumentMentions(t *testing.T) {
	doc := buildServiceCloudWatchLogsPolicy("prj-test", "srv-1")
	encoded := url.QueryEscape(doc) // GetRolePolicy returns URL-encoded documents

	if !policyDocumentMentions(encoded, testUsageLogGroup) {
		t.Fatal("expected current policy to cover the usage group")
	}

	// A policy written before usage logging only names the operational group.
	missingUsage := strings.ReplaceAll(doc, testUsageLogGroup, "")
	missingUsage = url.QueryEscape(missingUsage)
	if policyDocumentMentions(missingUsage, testUsageLogGroup) {
		t.Fatal("missingUsage policy must not count as covering the usage group")
	}
	if policyDocumentMentions(encoded, "") {
		t.Fatal("empty needle must never match")
	}
}

func TestCreateServiceLogGroupUsesInjectedClientAndTagsExisting(t *testing.T) {
	fake := newFakeLogsClient(map[string]int32{testServiceLogGroup: 7})
	d := usageLogsDeployer(fake, enabledLogging(7))
	if err := d.createServiceLogGroup(context.Background()); err != nil {
		t.Fatal(err)
	}
	if fake.called("TagResource") != 1 || fake.called("PutRetentionPolicy") != 1 || d.state.LogGroupName != testServiceLogGroup {
		t.Fatalf("calls=%v state=%+v", fake.calls, d.state)
	}
}
