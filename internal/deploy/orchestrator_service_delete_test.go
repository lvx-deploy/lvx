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

package deploy

import (
	"lvx-deploy/internal/deploy/deployment"
	"lvx-deploy/internal/deploy/render"
	"strings"
	"testing"
	"time"

	"lvx-deploy/internal/types"
	"lvx-deploy/internal/types/common"
	"lvx-deploy/internal/types/state"
)

func TestShouldWaitForASGDelete(t *testing.T) {
	o := &Orchestrator{ServiceWaitPolicy: ServiceWaitAuto}
	if !o.shouldWaitForASGDelete(1) {
		t.Fatal("auto should wait for single delete")
	}
	if !o.shouldWaitForASGDelete(3) {
		t.Fatal("auto should wait for multi delete (fan-out)")
	}

	o.ServiceWaitPolicy = ServiceWaitNever
	if o.shouldWaitForASGDelete(2) {
		t.Fatal("never should not wait")
	}

	o.ServiceWaitPolicy = ServiceWaitAlways
	if !o.shouldWaitForASGDelete(2) {
		t.Fatal("always should wait")
	}
	if o.shouldWaitForASGDelete(0) {
		t.Fatal("zero count should not wait")
	}
}

func TestCollectDeletingServices(t *testing.T) {
	o := &Orchestrator{
		Project: &types.Project{
			Services: []types.Service{
				{ID: "srv-a", OnDeploy: common.ActionDelete, Plan: types.ServiceConfig{Name: "a"}},
				{ID: "srv-b", OnDeploy: common.ActionCreate, Plan: types.ServiceConfig{Name: "b"}},
				{ID: "srv-c", OnDeploy: common.ActionDelete, Plan: types.ServiceConfig{Name: "c"}},
			},
		},
		StateProject: testObserved(&types.Project{}),
	}
	attachTestWorkspace(o, nil)
	got := o.collectDeletingServices()
	if len(got) != 2 {
		t.Fatalf("len=%d want 2", len(got))
	}
	if got[0].ID != "srv-a" || got[1].ID != "srv-c" {
		t.Fatalf("ids=%v", []string{got[0].ID, got[1].ID})
	}
}

func TestMarkDeleteASGStepSuccess(t *testing.T) {
	o := &Orchestrator{
		StateProject: testObserved(&types.Project{
			Services: []types.Service{{
				ID: "srv-x",
				State: types.ServiceState{
					DeployJournal: &state.AWSDeployJournal{
						Status:      state.StatusRunning,
						CurrentStep: types.StepAWSServiceDeleteASG,
						Steps: map[string]state.Step{
							types.StepAWSServiceDeleteASG: {Status: state.StatusRunning, StartedAt: "t0"},
						},
					},
				},
			}},
		}),
	}
	attachTestWorkspace(o, nil)
	o.markDeleteASGStepSuccess("srv-x")
	step := o.StateProject.Services[0].AWS.DeployJournal.Steps[types.StepAWSServiceDeleteASG]
	if step.Status != state.StatusSuccess {
		t.Fatalf("status=%q", step.Status)
	}
	if step.CompletedAt == "" {
		t.Fatal("expected CompletedAt")
	}
}

func TestServicesReadyForDeleteFinalize(t *testing.T) {
	services := []types.Service{{ID: "a"}, {ID: "b"}, {ID: "c"}}
	statuses := []deployment.ServiceASGDeletionStatus{
		{ServiceID: "a", Gone: true},
		{ServiceID: "b", Gone: false},
		{ServiceID: "c", Gone: true},
	}
	ready := servicesReadyForDeleteFinalize(services, statuses)
	if len(ready) != 2 || ready[0].ID != "a" || ready[1].ID != "c" {
		t.Fatalf("ready=%v", ready)
	}
}

func TestFormatASGDeletionStatusSummary(t *testing.T) {
	got := formatASGDeletionStatusSummary([]deployment.ServiceASGDeletionStatus{
		{ServiceName: "s1", Gone: true},
		{ServiceName: "s2", Gone: false, Summary: "1 instance(s) terminating"},
	})
	if !strings.Contains(got, "s1 deleted") || !strings.Contains(got, "s2 1 instance(s) terminating") {
		t.Fatalf("got %q", got)
	}
}

func TestServiceASGDeleteWatch_PlainContent(t *testing.T) {
	r, buf := testRenderer(false)
	r.WithClock(func() time.Time { return fixedWatchTime() })
	r.StartServiceASGDeleteWatch()
	r.UpdateServiceASGDeleteWatch(sampleASGDeleteStatuses())
	r.TickWatchHeartbeat()
	out := buf.String()
	if !strings.HasPrefix(out, "Waiting for service ASG deletion…\n\n12:00:00") {
		t.Fatalf("expected left-aligned ASG watch heading above the transitions:\n%s", out)
	}
	requireContainsAll(t, out,
		"12:00:00",
		"srv-a",
		"DELETING",
		"srv-b",
		"DELETED",
		"0s elapsed",
		"ASG delete can take several minutes",
		render.WatchDetachHintASGDelete,
	)
}
