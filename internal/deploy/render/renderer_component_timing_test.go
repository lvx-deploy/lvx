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
	"testing"
	"time"

	"lvx-deploy/internal/clioutput"
	"lvx-deploy/internal/types/common"
	"lvx-deploy/internal/types/state"
)

// componentTimingCase documents a component whose duration should span
// all journal sub-steps until its success/waiting/clear hook runs.
type componentTimingCase struct {
	name       string
	start      func(*Renderer)
	secondStep func(*Renderer)
	stepAt     time.Duration
	checkAt    time.Duration
}

func TestComponentTiming_Coverage(t *testing.T) {
	start := time.Date(2026, 8, 10, 12, 0, 0, 0, time.UTC)

	cases := []componentTimingCase{
		{
			name:       "docker hub credentials deploy",
			start:      func(r *Renderer) { r.OnDockerHubCredentialsDeployStart() },
			secondStep: func(r *Renderer) {},
			stepAt:     1 * time.Second, checkAt: 5 * time.Second,
		},
		{
			name:       "hugging face credentials deploy",
			start:      func(r *Renderer) { r.OnHuggingFaceCredentialsDeployStart() },
			secondStep: func(r *Renderer) {},
			stepAt:     1 * time.Second, checkAt: 4 * time.Second,
		},
		{
			name:  "network foundation deploy",
			start: func(r *Renderer) { r.OnDeployStart(common.ActionCreate) },
			secondStep: func(r *Renderer) {
				r.OnStepEvent(deployment.StepEvent{StepKey: "vpc", StepName: "Create VPC", Status: state.StatusRunning})
			},
			stepAt: 10 * time.Second, checkAt: 45 * time.Second,
		},
		{
			name:  "network edge deploy",
			start: func(r *Renderer) { r.OnNetworkEdgeStart(common.ActionCreate) },
			secondStep: func(r *Renderer) {
				r.OnStepEvent(deployment.StepEvent{StepKey: "alb", StepName: "Wait for load balancer", Status: state.StatusRunning})
			},
			stepAt: 12 * time.Second, checkAt: 50 * time.Second,
		},
		{
			name:  "network edge delete",
			start: func(r *Renderer) { r.OnNetworkEdgeDeleteStart("network") },
			secondStep: func(r *Renderer) {
				r.OnStepEvent(deployment.StepEvent{StepKey: "alb-del", StepName: "Delete load balancer", Status: state.StatusRunning})
			},
			stepAt: 8 * time.Second, checkAt: 40 * time.Second,
		},
		{
			name:  "network delete",
			start: func(r *Renderer) { r.OnDeleteStart("network") },
			secondStep: func(r *Renderer) {
				r.OnStepEvent(deployment.StepEvent{StepKey: "vpc-del", StepName: "Delete VPC", Status: state.StatusRunning})
			},
			stepAt: 5 * time.Second, checkAt: 30 * time.Second,
		},
		{
			name:  "service deploy",
			start: func(r *Renderer) { r.OnServiceDeployStart("api", "srv-api", common.ActionCreate) },
			secondStep: func(r *Renderer) {
				r.OnServiceStepEvent(deployment.StepEvent{StepKey: "asg", StepName: "Create auto-scaling group", Status: state.StatusRunning})
			},
			stepAt: 15 * time.Second, checkAt: 60 * time.Second,
		},
		{
			name:  "service delete",
			start: func(r *Renderer) { r.OnServiceDeleteStart("api", "srv-test01") },
			secondStep: func(r *Renderer) {
				r.OnServiceStepEvent(deployment.StepEvent{StepKey: "del-asg", StepName: "Delete auto-scaling group", Status: state.StatusRunning})
			},
			stepAt: 10 * time.Second, checkAt: 35 * time.Second,
		},
		{
			name:  "endpoint deploy",
			start: func(r *Renderer) { r.OnEndpointDeployStart("public", "ept-public", common.ActionCreate) },
			secondStep: func(r *Renderer) {
				r.OnEndpointStepEvent(deployment.StepEvent{StepKey: "rule", StepName: "Create listener rule", Status: state.StatusRunning})
			},
			stepAt: 6 * time.Second, checkAt: 22 * time.Second,
		},
		{
			name:  "endpoint delete",
			start: func(r *Renderer) { r.OnEndpointDeleteStart("public", "ept-test01") },
			secondStep: func(r *Renderer) {
				r.OnEndpointStepEvent(deployment.StepEvent{StepKey: "rule-del", StepName: "Delete listener rule", Status: state.StatusRunning})
			},
			stepAt: 4 * time.Second, checkAt: 18 * time.Second,
		},
		{
			name:  "key deploy",
			start: func(r *Renderer) { r.OnKeyDeployStart("main", "key-main") },
			secondStep: func(r *Renderer) {
				r.OnKeyStepEvent(deployment.StepEvent{StepKey: "sm", StepName: "Create secret", Status: state.StatusRunning})
			},
			stepAt: 3 * time.Second, checkAt: 12 * time.Second,
		},
		{
			name:  "key delete",
			start: func(r *Renderer) { r.OnKeyDeleteStart("main", "key-test01") },
			secondStep: func(r *Renderer) {
				r.OnKeyStepEvent(deployment.StepEvent{StepKey: "sm-del", StepName: "Delete secret", Status: state.StatusRunning})
			},
			stepAt: 3 * time.Second, checkAt: 11 * time.Second,
		},
		{
			name:  "model delete",
			start: func(r *Renderer) { r.OnModelDeleteStart("llama", "mdl-test01") },
			secondStep: func(r *Renderer) {
				r.OnModelStepEvent(deployment.StepEvent{StepKey: "s3", StepName: "Delete artifacts", Status: state.StatusRunning})
			},
			stepAt: 2 * time.Second, checkAt: 9 * time.Second,
		},
		{
			name:  "image delete",
			start: func(r *Renderer) { r.OnImageDeleteStart("bundle", "img-test01") },
			secondStep: func(r *Renderer) {
				r.OnImageStepEvent(deployment.StepEvent{StepKey: "ami", StepName: "Deregister built launch image", Status: state.StatusRunning})
			},
			stepAt: 2 * time.Second, checkAt: 7 * time.Second,
		},
		{
			name: "model staging task",
			start: func(r *Renderer) {
				r.emitWatchTaskEvent("tsk-1", stagingTaskComponentKey("tsk-1"), common.StagingTaskStatusRunning, common.StagingProgress{}, watchTaskLabels{running: "Staging llama" + clioutput.ProgressEllipsis}, 0, false)
			},
			secondStep: func(r *Renderer) {
				r.emitWatchTaskEvent("tsk-1", stagingTaskComponentKey("tsk-1"), common.StagingTaskStatusRunning, common.StagingProgress{Phase: common.StagingPhaseDownloading, Percent: 50}, watchTaskLabels{running: "Staging llama" + clioutput.ProgressEllipsis}, 0, false)
			},
			stepAt: 20 * time.Second, checkAt: 55 * time.Second,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r, _ := testRenderer(false)
			now := start
			r.clock = func() time.Time { return now }
			r.deployStartedAt = start
			r.deployFooterActive = true

			tc.start(r)
			now = start.Add(tc.stepAt)
			tc.secondStep(r)
			now = start.Add(tc.checkAt)

			if got := r.componentElapsed(r.activeComponentKey); got != tc.checkAt {
				t.Fatalf("component duration = %s, want %s", got, tc.checkAt)
			}
		})
	}
}

func TestComponentTiming_EndpointWaitingClears(t *testing.T) {
	r, _ := testRenderer(false)
	r.OnEndpointDeployStart("api", "ept-api", common.ActionCreate)
	if r.activeComponentKey == "" {
		t.Fatal("expected active component after endpoint deploy start")
	}
	r.OnEndpointWaiting("api", nil)
	if r.activeComponentKey != "" {
		t.Fatalf("endpoint waiting should clear active component, got %q", r.activeComponentKey)
	}
}

func TestComponentTiming_ASGDeleteSkipClearsService(t *testing.T) {
	r, _ := testRenderer(false)
	r.OnServiceDeleteStart("api", "srv-test01")
	r.OnASGDeleteDetached(1)
	if r.activeComponentKey != "" {
		t.Fatalf("ASG detach should clear service component, got %q", r.activeComponentKey)
	}
}
