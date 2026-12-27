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

package staging

import (
	"context"
	"errors"
	"path/filepath"
	"reflect"
	"testing"

	"lvx-deploy/internal/defaults"
	"lvx-deploy/internal/deploy/providers/aws"
	"lvx-deploy/internal/repository"
	"lvx-deploy/internal/types"
	"lvx-deploy/internal/types/common"
	"lvx-deploy/internal/types/plan"
	"lvx-deploy/internal/types/state"
)

type stagingSaveRepository struct {
	repository.Repository
	writes []string
	fail   string
}

func (r *stagingSaveRepository) WriteState(p state.Project) error {
	r.writes = append(r.writes, "state")
	if r.fail == "state" {
		return errors.New("injected state save failure")
	}
	return r.Repository.WriteState(p)
}

func (r *stagingSaveRepository) WritePlan(p plan.Project) error {
	r.writes = append(r.writes, "plan")
	if r.fail == "plan" {
		return errors.New("injected plan save failure")
	}
	return r.Repository.WritePlan(p)
}

// Exercises the save boundary used after cancellation, without opening an AWS
// session. Cloud queue/worker cancellation is covered by the provider tests.
func TestStagingCancelReconcileAndSave(t *testing.T) {
	for _, fail := range []string{"", "state", "plan"} {
		name := fail
		if name == "" {
			name = "success"
		}
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			disk := repository.NewWithPaths(filepath.Join(dir, "lvx-plan.yaml"), filepath.Join(dir, "lvx-state.yaml"))
			desired := plan.Project{ID: "prj-test1234", Network: plan.Network{Edge: plan.NetworkEdge{WAF: plan.NetworkEdgeWAF{RateLimitPerFiveMin: defaults.DefaultEdgeWAFRateLimitPerFiveMin}}}, Models: []plan.Model{
				{Component: plan.Component{ID: "mdl-ready001", OnDeploy: common.ActionCreate}},
				{Component: plan.Component{ID: "mdl-cancel01", OnDeploy: common.ActionCreate}},
				{Component: plan.Component{ID: "mdl-delete01", OnDeploy: common.ActionDelete}},
			}, Images: []plan.Image{{Component: plan.Component{ID: "img-ready001", OnDeploy: common.ActionUpdate}, Resolved: &plan.ImageResolution{Fingerprint: "build-1"}}}}
			before := state.Project{ID: desired.ID}
			if err := disk.WritePlan(desired); err != nil {
				t.Fatal(err)
			}
			if err := disk.WriteState(before); err != nil {
				t.Fatal(err)
			}
			observed := state.Project{ID: desired.ID, Models: []state.Model{
				{Component: state.ComponentID("mdl-ready001"), Status: state.ModelStatusReady},
				{Component: state.ComponentID("mdl-cancel01"), Status: state.ModelStatusError, Staging: state.ModelStaging{Error: &common.StagingError{Message: "cancelled"}}},
				{Component: state.ComponentID("mdl-delete01"), Status: state.ModelStatusReady},
			}, Images: []state.Image{{Component: state.ComponentID("img-ready001"), Status: state.ImageStatusReady, Build: state.ImageBuild{Destination: state.ImageDestination{Fingerprint: "build-1", AMIID: "ami-ready"}}}}}
			// No AWS state means reconciliation has no remote work to perform.
			provider, err := aws.NewProvider(&types.Project{})
			if err != nil {
				t.Fatal(err)
			}
			recorder := &stagingSaveRepository{Repository: disk, fail: fail}
			session := &awsStagingSession{provider: provider, repo: recorder, plan: desired, state: observed}
			err = session.reconcileAndSave(context.Background())
			if (err != nil) != (fail != "") {
				t.Fatalf("save error=%v, injected failure=%q", err, fail)
			}
			wantWrites := []string{"state", "plan"}
			if fail == "state" {
				wantWrites = []string{"state"}
			}
			if !reflect.DeepEqual(recorder.writes, wantWrites) {
				t.Fatalf("writes=%v, want %v", recorder.writes, wantWrites)
			}
			gotState, gotPlan, err := disk.ReadBothProjects()
			if err != nil {
				t.Fatal(err)
			}
			wantModels := 3
			if fail == "state" {
				wantModels = 0
			}
			if len(gotState.Models) != wantModels {
				t.Fatalf("persisted model count=%d, want %d", len(gotState.Models), wantModels)
			}
			if fail != "state" && (gotState.Models[1].Status != state.ModelStatusError || gotState.Images[0].Build.Destination.AMIID != "ami-ready") {
				t.Fatalf("lost cancellation or completed image: %+v", gotState)
			}
			wantReady, wantImage := common.ActionCreate, common.ActionUpdate
			if fail == "" {
				wantReady = ""
				wantImage = ""
			}
			if gotPlan.Models[0].OnDeploy != wantReady || gotPlan.Images[0].OnDeploy != wantImage || gotPlan.Models[1].OnDeploy != common.ActionCreate || gotPlan.Models[2].OnDeploy != common.ActionDelete {
				t.Fatalf("unexpected saved intent: models=%+v images=%+v", gotPlan.Models, gotPlan.Images)
			}
			// Both a repeated success and a retry after either save failure converge.
			recorder.fail = ""
			if err := session.reconcileAndSave(context.Background()); err != nil {
				t.Fatal(err)
			}
			settled, err := disk.ReadPlan()
			if err != nil {
				t.Fatal(err)
			}
			if settled.Models[0].OnDeploy != "" || settled.Images[0].OnDeploy != "" || settled.Models[1].OnDeploy != common.ActionCreate || settled.Models[2].OnDeploy != common.ActionDelete {
				t.Fatalf("retry lost pending/delete intent: %+v", settled)
			}
		})
	}
}
