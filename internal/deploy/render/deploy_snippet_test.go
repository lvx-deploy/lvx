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

package render

import (
	"lvx-deploy/internal/deploy/deployment"
	"strings"
	"testing"
	"time"

	"lvx-deploy/internal/clioutput"
	"lvx-deploy/internal/types"
	"lvx-deploy/internal/types/common"
	"lvx-deploy/internal/types/state"
)

func TestDeployOutputSnippet_SessionStartGolden(t *testing.T) {
	r, buf := testRenderer(false)
	start := time.Date(2026, 8, 10, 16, 0, 0, 0, time.UTC)
	r.clock = func() time.Time { return start }

	entries := []clioutput.HeaderEntry{
		{Key: "Provider", Value: "AWS"},
		{Key: "Region", Value: "us-west-2"},
		{Key: "Account", Value: "123456789012"},
	}
	r.PrintCommandHeader("demo", "prj-test", entries)
	r.OnDeploymentStart()
	r.OnDeployStart(common.ActionCreate)
	r.OnStepEvent(deployment.StepEvent{StepKey: "aws.network.foundation.vpc", StepName: "Create VPC", Status: state.StatusRunning})
	r.OnStepEvent(deployment.StepEvent{StepKey: "aws.network.foundation.vpc", StepName: "Create VPC", Status: state.StatusSuccess})

	got := buf.String()
	clioutput.AssertDocumentInvariants(t, "deploy_session_start", got)
	clioutput.AssertGolden(t, "deploy_session_start", got)
}

func TestDeployOutputSnippet_StagingDetachGolden(t *testing.T) {
	r, buf := testRenderer(false)
	defer r.endDeployFooter()
	r.Header()
	r.StartImageBuildWatch(false)
	r.OnStagingSkipped()
	r.EndStagingWatch()

	got := buf.String()
	clioutput.AssertGolden(t, "deploy_staging_detach", got)
}

func TestDeployOutputSnippet_StagingWatchCompleteGolden(t *testing.T) {
	r, buf := testRenderer(false)
	defer r.endDeployFooter()
	start := time.Date(2026, 8, 10, 12, 0, 0, 0, time.UTC)
	now := start
	r.clock = func() time.Time { return now }

	r.Header()
	r.StartModelStagingWatch()
	now = start.Add(2 * time.Minute)
	r.EndStagingWatch()

	got := buf.String()
	clioutput.AssertGolden(t, "deploy_staging_watch_complete", got)
}

func TestDeployOutputSnippet_NetworkFoundationStreamGolden(t *testing.T) {
	r, buf := testRenderer(false)
	start := time.Date(2026, 8, 10, 16, 0, 0, 0, time.UTC)
	now := start
	r.clock = func() time.Time { return now }

	r.PrintCommandHeader("demo", "prj-test", []clioutput.HeaderEntry{
		{Key: "Provider", Value: "AWS"},
		{Key: "Region", Value: "us-west-2"},
		{Key: "Account", Value: "123456789012"},
	})
	r.OnDeploymentStart()
	r.OnDeployStart(common.ActionCreate)

	emitRunning := func(stepKey, stepName string) {
		r.OnStepEvent(deployment.StepEvent{StepKey: stepKey, StepName: stepName, Status: state.StatusRunning})
	}
	emitSuccess := func(stepKey, stepName string) {
		r.OnStepEvent(deployment.StepEvent{StepKey: stepKey, StepName: stepName, Status: state.StatusSuccess})
	}

	// Matches networkCreateSubstepStartLabels + journal success for foundationSteps().
	emitRunning(types.StepAWSCreateVPC, "Create VPC")
	emitSuccess(types.StepAWSCreateVPC, types.StepDisplayName[types.StepAWSCreateVPC])

	emitRunning(types.StepAWSCreateIGW, "Create Internet Gateway")
	emitRunning(types.StepAWSCreateIGW, "Attach Internet Gateway to VPC")
	emitSuccess(types.StepAWSCreateIGW, types.StepDisplayName[types.StepAWSCreateIGW])

	subnetStart := start.Add(time.Second)
	now = subnetStart
	r.clock = func() time.Time { return now }
	emitRunning(types.StepAWSCreateSubnetsPublic, "Create public subnets")
	now = subnetStart.Add(clioutput.ProgressStepSuccessLogThreshold + time.Second)
	r.clock = func() time.Time { return now }
	emitSuccess(types.StepAWSCreateSubnetsPublic, types.StepDisplayName[types.StepAWSCreateSubnetsPublic])

	emitRunning(types.StepAWSCreateRouteTablesPublic, "Create public route tables")
	emitRunning(types.StepAWSCreateRouteTablesPublic, "Create Internet Gateway routes")
	emitRunning(types.StepAWSCreateRouteTablesPublic, "Associate route tables to subnets")
	emitSuccess(types.StepAWSCreateRouteTablesPublic, types.StepDisplayName[types.StepAWSCreateRouteTablesPublic])

	got := buf.String()
	clioutput.AssertDocumentInvariants(t, "deploy_network_foundation_stream", got)
	clioutput.AssertGolden(t, "deploy_network_foundation_stream", got)
}

func TestDeployOutputSnippet_NetworkEdgePhaseGolden(t *testing.T) {
	r, buf := testRenderer(false)
	start := time.Date(2026, 8, 10, 16, 1, 0, 0, time.UTC)
	now := start
	r.clock = func() time.Time { return now }

	entries := []clioutput.HeaderEntry{
		{Key: "Provider", Value: "AWS"},
		{Key: "Region", Value: "us-west-2"},
		{Key: "Account", Value: "123456789012"},
	}
	r.PrintCommandHeader("demo", "prj-test", entries)
	r.OnDeploymentStart()
	r.OnNetworkEdgeStart(common.ActionCreate)

	// Fast step (≤5s): running line only - no per-step [✓] line.
	r.OnStepEvent(deployment.StepEvent{StepKey: "aws.network.edge.alb", StepName: "Create ALB", Status: state.StatusRunning})
	r.OnStepEvent(deployment.StepEvent{StepKey: "aws.network.edge.alb", StepName: "Create ALB", Status: state.StatusSuccess})

	natStart := start.Add(time.Second)
	now = natStart
	r.clock = func() time.Time { return now }
	r.OnStepEvent(deployment.StepEvent{StepKey: "aws.network.edge.nat", StepName: "Create NAT gateway", Status: state.StatusRunning})
	now = natStart.Add(clioutput.ProgressStepSuccessLogThreshold + time.Second)
	r.clock = func() time.Time { return now }
	r.OnStepEvent(deployment.StepEvent{StepKey: "aws.network.edge.nat", StepName: "Create NAT gateway", Status: state.StatusSuccess})

	r.OnDeploySuccess(common.ActionCreate)

	got := buf.String()
	clioutput.AssertDocumentInvariants(t, "deploy_network_edge_phase", got)
	clioutput.AssertGolden(t, "deploy_network_edge_phase", got)
}

func TestDeployOutputSnippet_ServiceDeleteFinalizeGolden(t *testing.T) {
	r, buf := testRenderer(false)
	start := time.Date(2026, 3, 15, 23, 11, 17, 0, time.UTC)
	now := start
	r.clock = func() time.Time { return now }

	r.PrintCommandHeader("demo", "prj-test", []clioutput.HeaderEntry{
		{Key: "Provider", Value: "AWS"},
		{Key: "Region", Value: "us-west-2"},
		{Key: "Account", Value: "123456789012"},
	})
	r.OnDeploymentStart()

	r.OnServiceDeleteStart("tiny2", "srv-tiny20001")
	now = start.Add(8 * time.Minute)
	r.clock = func() time.Time { return now }
	r.OnServiceDeleteFinalize("tiny2")

	steps := []struct {
		key, name string
		delta     time.Duration
	}{
		{types.StepAWSServiceDeleteLT, "Delete launch template", 0},
		{types.StepAWSServiceDeleteTG, "Delete target group", time.Second},
		{types.StepAWSServiceDeleteSG, "Delete security group", time.Second},
		{types.StepAWSServiceDeleteIAM, "Delete IAM role", 2 * time.Second},
		{types.StepAWSServiceAuthManifestDelete, "Delete service auth manifest from S3", 2 * time.Second},
		{types.StepAWSServiceLogsDelete, "Delete CloudWatch log group", time.Second},
	}
	for _, step := range steps {
		now = now.Add(step.delta)
		r.clock = func() time.Time { return now }
		r.OnServiceStepEvent(deployment.StepEvent{StepKey: step.key, StepName: step.name, Status: state.StatusRunning})
		r.OnServiceStepEvent(deployment.StepEvent{StepKey: step.key, StepName: step.name, Status: state.StatusSuccess})
	}

	now = start.Add(10*time.Minute + 47*time.Second)
	r.clock = func() time.Time { return now }
	r.OnServiceDeleteSuccess("tiny2")

	got := buf.String()
	clioutput.AssertGolden(t, "deploy_service_delete_finalize", got)
}

func TestDeployOutputSnippet_DeleteFailureRetryGuidance(t *testing.T) {
	tests := []struct {
		name  string
		start func(*Renderer)
		fail  func(*Renderer)
		retry func(*Renderer)
	}{
		{
			name:  "service",
			start: func(r *Renderer) { r.OnServiceDeleteStart("api", "srv-test01") },
			fail: func(r *Renderer) {
				r.OnServiceDeleteStepEvent(deployment.StepEvent{
					StepKey: types.StepAWSServiceDeleteTG, StepName: "Delete target group", Status: state.StatusRunning,
				})
				r.OnServiceDeleteStepEvent(deployment.StepEvent{
					StepKey: types.StepAWSServiceDeleteTG, StepName: "Delete target group", Status: state.StatusFailed, Error: "target group still in use",
				})
			},
			retry: func(r *Renderer) {
				r.OnServiceDeleteStart("api", "srv-test01")
				r.OnServiceDeleteFinalize("api")
				r.OnServiceDeleteStepEvent(deployment.StepEvent{
					StepKey: types.StepAWSServiceDeleteTG, StepName: "Delete target group", Status: state.StatusRunning,
				})
				r.OnServiceDeleteStepEvent(deployment.StepEvent{
					StepKey: types.StepAWSServiceDeleteTG, StepName: "Delete target group", Status: state.StatusSuccess,
				})
				r.OnServiceDeleteSuccess("api")
			},
		},
		{
			name:  "endpoint",
			start: func(r *Renderer) { r.OnEndpointDeleteStart("api", "ept-test01") },
			fail: func(r *Renderer) {
				r.OnEndpointDeleteStepEvent(deployment.StepEvent{
					StepKey: types.StepAWSEndpointCertificateRelease, StepName: "Release TLS certificate if unused", Status: state.StatusRunning,
				})
				r.OnEndpointDeleteStepEvent(deployment.StepEvent{
					StepKey: types.StepAWSEndpointCertificateRelease, StepName: "Release TLS certificate if unused", Status: state.StatusFailed, Error: "certificate still attached",
				})
			},
			retry: func(r *Renderer) {
				r.OnEndpointDeleteStart("api", "ept-test01")
				r.OnEndpointDeleteStepEvent(deployment.StepEvent{
					StepKey: types.StepAWSEndpointCertificateRelease, StepName: "Release TLS certificate if unused", Status: state.StatusRunning,
				})
				r.OnEndpointDeleteStepEvent(deployment.StepEvent{
					StepKey: types.StepAWSEndpointCertificateRelease, StepName: "Release TLS certificate if unused", Status: state.StatusSuccess,
				})
				r.OnEndpointDeleteSuccess("api")
			},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			r, buf := testRenderer(false)
			tc.start(r)
			tc.fail(r)
			tc.retry(r)
			out := buf.String()
			requireContainsAll(t, out,
				"failed:",
				"Partial deletion state saved for retry",
				"Run 'lvx deploy' again to continue",
				"deleted successfully",
			)
			if strings.Count(out, "Run 'lvx deploy' again to continue") != 1 {
				t.Fatalf("retry guidance should be emitted once for the failed attempt:\n%s", out)
			}
			if strings.Contains(out, "Preserving created resources") {
				t.Fatalf("delete failure used create retry guidance:\n%s", out)
			}
		})
	}
}
