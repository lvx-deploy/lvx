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

package inflight

import (
	"testing"

	"lvx-deploy/internal/planner"
	"lvx-deploy/internal/types"
	"lvx-deploy/internal/types/common"
	"lvx-deploy/internal/types/plan"
	"lvx-deploy/internal/types/state"
)

func imageInFlight(id string) Report {
	return Report{ImageBuilds: []Item{{Kind: KindImageBuild, ID: id}}}
}

func TestClassifyDeploySession_DerivedAuthStaging(t *testing.T) {
	for _, tc := range []struct {
		name         string
		newImage     bool
		modelStaging bool
		want         SessionKind
	}{
		{name: "active image resumes", want: SessionResume},
		{name: "new ready image blocks", newImage: true, want: SessionBlocked},
		{name: "build deferred behind model staging resumes", modelStaging: true, want: SessionResume},
	} {
		t.Run(tc.name, func(t *testing.T) {
			project := &types.Project{Assets: types.ProjectAssets{
				Images: []plan.Image{{Component: plan.Component{ID: "img-active"}, ModelID: "mdl-test"}},
			}}
			deployed := &types.Project{Assets: types.ProjectAssets{
				StateImages: []state.Image{{Component: state.ComponentID("img-active"), Status: state.ImageStatusBuilding}},
				StateModels: []state.Model{{Component: state.ComponentID("mdl-test"), Status: state.ModelStatusReady}},
			}}
			report := imageInFlight("img-active")
			if tc.newImage {
				project.Assets.Images = append(project.Assets.Images, plan.Image{
					Component: plan.Component{ID: "img-new", OnDeploy: common.ActionCreate}, ModelID: "mdl-test",
				})
			}
			if tc.modelStaging {
				report = modelInFlight("mdl-test")
				project.Assets.Images[0].OnDeploy = common.ActionCreate
				deployed.Assets.StateImages = nil
				deployed.Assets.StateModels[0].Status = state.ModelStatusStaging
			}
			project.Assets.StateImages = deployed.Assets.StateImages
			project.Assets.StateModels = deployed.Assets.StateModels
			execPlan, err := planner.BuildExecutionPlan(project, deployed, planner.ExecutionPlanOptions{Mode: planner.PlanModeLocal})
			if err != nil {
				t.Fatal(err)
			}
			if len(execPlan.Operations) < 2 || execPlan.Operations[0].ComponentID != planner.LvxAuthBinariesComponentID {
				t.Fatalf("expected derived staging operation: %+v", execPlan.Operations)
			}
			if got := ClassifyDeploySession(execPlan, report, project); got != tc.want {
				t.Fatalf("session = %v, want %v", got, tc.want)
			}
		})
	}
}

func modelInFlight(id string) Report {
	return Report{ModelStaging: []Item{{Kind: KindModelStaging, ID: id}}}
}

func serviceBootstrapping(id string) Report {
	return Report{ServicesBootstrapping: []Item{{Kind: KindServiceBootstrap, ID: id}}}
}

func serviceDeleting(id string) Report {
	return Report{ServicesDeleting: []Item{{Kind: KindServiceDelete, ID: id}}}
}

func TestCascadeServiceDeleteResumeDefersRemainingDeletes(t *testing.T) {
	project := &types.Project{OnDeploy: common.ActionDelete}
	report := serviceDeleting("srv-delete")
	ops := []planner.Operation{
		{Action: common.ActionDelete, ComponentType: common.ComponentKindService, ComponentID: "srv-delete"},
		{Action: common.ActionDelete, ComponentType: common.ComponentKindImage, ComponentID: "img-delete"},
		{Action: common.ActionDelete, ComponentType: common.ComponentKindNetwork, ComponentID: planner.NetworkEdgeComponentID},
		{Action: common.ActionDelete, ComponentType: common.ComponentKindProject, ComponentID: planner.ProjectComponentID},
	}
	plan := &planner.ExecutionPlan{Operations: ops}
	if got := ClassifyDeploySession(plan, report, project); got != SessionResume {
		t.Fatalf("cascade session = %v, want resume", got)
	}
	for _, extra := range []planner.Operation{
		{Action: common.ActionCreate, ComponentType: common.ComponentKindImage, ComponentID: "img-new"},
		{Action: common.ActionDelete, ComponentType: common.ComponentKindService, ComponentID: "srv-other"},
		{Action: common.ActionDelete, ComponentType: common.ComponentKindEndpoint, ComponentID: "ept-new"},
	} {
		withNew := &planner.ExecutionPlan{Operations: append(append([]planner.Operation{}, ops...), extra)}
		if got := ClassifyDeploySession(withNew, report, project); got != SessionBlocked {
			t.Fatalf("new operation %+v: session = %v, want blocked", extra, got)
		}
	}
	if CascadeServiceDeleteResume(plan, Report{ServicesDeleting: report.ServicesDeleting, ImageBuilds: []Item{{ID: "img-building"}}}, project) {
		t.Fatal("concurrent image work must not be treated as a cascade-only resume")
	}
	project.Services = []types.Service{{ID: "srv-other", OnDeploy: common.ActionDelete}}
	if CascadeServiceDeleteResume(plan, report, project) {
		t.Fatal("unprojected service delete must not run during resume")
	}
}

func TestClassifyDeploySession(t *testing.T) {
	tests := []struct {
		name     string
		plan     *planner.ExecutionPlan
		inFlight Report
		project  *types.Project
		want     SessionKind
	}{
		{
			name:     "no in-flight empty plan",
			plan:     &planner.ExecutionPlan{},
			inFlight: Report{},
			want:     SessionApply,
		},
		{
			name: "no in-flight service create",
			plan: &planner.ExecutionPlan{
				Operations: []planner.Operation{{
					Action:        common.ActionCreate,
					ComponentType: common.ComponentKindService,
					ComponentID:   "srv-new00001",
				}},
			},
			inFlight: Report{},
			want:     SessionApply,
		},
		{
			name:     "in-flight image empty ops",
			plan:     &planner.ExecutionPlan{Operations: nil},
			inFlight: imageInFlight("img-11111111"),
			want:     SessionResume,
		},
		{
			name: "in-flight image matching build op",
			plan: &planner.ExecutionPlan{
				Operations: []planner.Operation{{
					Action:        common.ActionStaging,
					ComponentType: common.ComponentKindImage,
					ComponentID:   "img-11111111",
				}},
			},
			inFlight: imageInFlight("img-11111111"),
			want:     SessionResume,
		},
		{
			name: "in-flight image different build op",
			plan: &planner.ExecutionPlan{
				Operations: []planner.Operation{{
					Action:        common.ActionStaging,
					ComponentType: common.ComponentKindImage,
					ComponentID:   "img-other001",
				}},
			},
			inFlight: imageInFlight("img-11111111"),
			want:     SessionBlocked,
		},
		{
			name: "in-flight image new service without project context blocked",
			plan: &planner.ExecutionPlan{
				Operations: []planner.Operation{{
					Action:        common.ActionCreate,
					ComponentType: common.ComponentKindService,
					ComponentID:   "srv-new00001",
				}},
			},
			inFlight: imageInFlight("img-11111111"),
			want:     SessionBlocked,
		},
		{
			name: "in-flight image service waiting on build resumes",
			plan: &planner.ExecutionPlan{
				Operations: []planner.Operation{{
					Action:        common.ActionCreate,
					ComponentType: common.ComponentKindService,
					ComponentID:   "srv-new00001",
					Component: types.Service{
						ID: "srv-new00001",
						Plan: types.ServiceConfig{
							ImageID: "img-11111111",
						},
					},
				}},
			},
			inFlight: imageInFlight("img-11111111"),
			project:  projectServiceWaitingOnImage("srv-new00001", "img-11111111"),
			want:     SessionResume,
		},
		{
			name: "in-flight model staging op",
			plan: &planner.ExecutionPlan{
				Operations: []planner.Operation{{
					Action:        common.ActionStaging,
					ComponentType: common.ComponentKindModel,
					ComponentID:   "mdl-22222222",
				}},
			},
			inFlight: modelInFlight("mdl-22222222"),
			want:     SessionResume,
		},
		{
			name: "in-flight model worker op",
			plan: &planner.ExecutionPlan{
				Operations: []planner.Operation{{
					Action:        common.ActionStaging,
					ComponentType: common.ComponentKindStagingWorker,
					ComponentID:   planner.ModelStagingWorkerComponentID,
				}},
			},
			inFlight: Report{ModelStagingWorkers: true},
			want:     SessionResume,
		},
		{
			name: "staging workers endpoint create blocked",
			plan: &planner.ExecutionPlan{
				Operations: []planner.Operation{{
					Action:        common.ActionCreate,
					ComponentType: common.ComponentKindEndpoint,
					ComponentID:   "ept-33333333",
				}},
			},
			inFlight: modelInFlight("mdl-22222222"),
			want:     SessionBlocked,
		},
		{
			name: "deploying service create op resume",
			plan: &planner.ExecutionPlan{
				Operations: []planner.Operation{{
					Action:        common.ActionCreate,
					ComponentType: common.ComponentKindService,
					ComponentID:   "srv-44444444",
				}},
			},
			inFlight: serviceBootstrapping("srv-44444444"),
			want:     SessionResume,
		},
		{
			name: "new update during initial service create blocked",
			plan: &planner.ExecutionPlan{
				Operations: []planner.Operation{{
					Action:        common.ActionUpdate,
					ComponentType: common.ComponentKindService,
					ComponentID:   "srv-44444444",
				}},
			},
			inFlight: serviceBootstrapping("srv-44444444"),
			project: &types.Project{Services: []types.Service{{
				ID: "srv-44444444",
				State: types.ServiceState{
					Status: state.ServiceStatusDeploying,
				},
			}}},
			want: SessionBlocked,
		},
		{
			name: "deploying service update with prior snapshot resumes",
			plan: &planner.ExecutionPlan{
				Operations: []planner.Operation{{
					Action:        common.ActionUpdate,
					ComponentType: common.ComponentKindService,
					ComponentID:   "srv-44444444",
				}},
			},
			inFlight: serviceBootstrapping("srv-44444444"),
			project: &types.Project{Services: []types.Service{{
				ID: "srv-44444444",
				State: types.ServiceState{
					Status:            state.ServiceStatusDeploying,
					ReconciledScaling: &state.ServiceReconciledScaling{MinInstances: 1, MaxInstances: 1},
				},
			}}},
			want: SessionResume,
		},
		{
			name: "deploying service plus new service blocked",
			plan: &planner.ExecutionPlan{
				Operations: []planner.Operation{
					{
						Action:        common.ActionCreate,
						ComponentType: common.ComponentKindService,
						ComponentID:   "srv-44444444",
					},
					{
						Action:        common.ActionCreate,
						ComponentType: common.ComponentKindService,
						ComponentID:   "srv-other001",
					},
				},
			},
			inFlight: serviceBootstrapping("srv-44444444"),
			want:     SessionBlocked,
		},
		{
			name: "deleting service matching delete resumes",
			plan: &planner.ExecutionPlan{Operations: []planner.Operation{{
				Action: common.ActionDelete, ComponentType: common.ComponentKindService, ComponentID: "srv-delete1",
			}}},
			inFlight: serviceDeleting("srv-delete1"),
			want:     SessionResume,
		},
		{
			name: "deleting service plus new intent blocked",
			plan: &planner.ExecutionPlan{Operations: []planner.Operation{
				{Action: common.ActionDelete, ComponentType: common.ComponentKindService, ComponentID: "srv-delete1"},
				{Action: common.ActionCreate, ComponentType: common.ComponentKindService, ComponentID: "srv-new00001"},
			}},
			inFlight: serviceDeleting("srv-delete1"),
			want:     SessionBlocked,
		},
		{
			name: "deleting different service blocked",
			plan: &planner.ExecutionPlan{Operations: []planner.Operation{{
				Action: common.ActionDelete, ComponentType: common.ComponentKindService, ComponentID: "srv-other001",
			}}},
			inFlight: serviceDeleting("srv-delete1"),
			want:     SessionBlocked,
		},
		{
			name: "network foundation repair during image build",
			plan: &planner.ExecutionPlan{
				Operations: []planner.Operation{{
					Action:        common.ActionRepair,
					ComponentType: common.ComponentKindNetwork,
					ComponentID:   planner.NetworkFoundationRepairComponentID,
				}},
			},
			inFlight: imageInFlight("img-11111111"),
			want:     SessionResume,
		},
		{
			name: "network edge create during image build blocked",
			plan: &planner.ExecutionPlan{
				Operations: []planner.Operation{{
					Action:        common.ActionCreate,
					ComponentType: common.ComponentKindNetwork,
					ComponentID:   planner.NetworkEdgeComponentID,
				}},
			},
			inFlight: imageInFlight("img-11111111"),
			want:     SessionBlocked,
		},
		{
			name: "delete in-flight image applies",
			plan: &planner.ExecutionPlan{
				Operations: []planner.Operation{{
					Action:        common.ActionDelete,
					ComponentType: common.ComponentKindImage,
					ComponentID:   "img-11111111",
				}},
			},
			inFlight: imageInFlight("img-11111111"),
			want:     SessionApply,
		},
		{
			name: "delete in-flight image plus new service blocked",
			plan: &planner.ExecutionPlan{
				Operations: []planner.Operation{
					{
						Action:        common.ActionDelete,
						ComponentType: common.ComponentKindImage,
						ComponentID:   "img-11111111",
					},
					{
						Action:        common.ActionCreate,
						ComponentType: common.ComponentKindService,
						ComponentID:   "srv-new00001",
					},
				},
			},
			inFlight: imageInFlight("img-11111111"),
			want:     SessionBlocked,
		},
		{
			name: "delete other image during build blocked",
			plan: &planner.ExecutionPlan{
				Operations: []planner.Operation{{
					Action:        common.ActionDelete,
					ComponentType: common.ComponentKindImage,
					ComponentID:   "img-other001",
				}},
			},
			inFlight: imageInFlight("img-11111111"),
			want:     SessionBlocked,
		},
		{
			name: "delete during staging blocked",
			plan: &planner.ExecutionPlan{
				Operations: []planner.Operation{{
					Action:        common.ActionDelete,
					ComponentType: common.ComponentKindKey,
					ComponentID:   "key-55555555",
				}},
			},
			inFlight: modelInFlight("mdl-22222222"),
			want:     SessionBlocked,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := ClassifyDeploySession(tt.plan, tt.inFlight, tt.project)
			if got != tt.want {
				t.Fatalf("ClassifyDeploySession() = %v, want %v", got, tt.want)
			}
		})
	}
}

func projectServiceWaitingOnImage(srvID, imgID string) *types.Project {
	return &types.Project{
		Services: []types.Service{{
			ID: srvID,
			Plan: types.ServiceConfig{
				ImageID: imgID,
			},
		}},
		Assets: types.ProjectAssets{
			StateImages: []state.Image{{
				Component: state.ComponentID(imgID),
				Status:    state.ImageStatusBuilding,
			}},
		},
	}
}

func TestHasNewIntentBeyondInFlight(t *testing.T) {
	inFlight := imageInFlight("img-11111111")
	if HasNewIntentBeyondInFlight(nil, inFlight, nil) {
		t.Fatal("nil plan should not report new intent")
	}
	if HasNewIntentBeyondInFlight(&planner.ExecutionPlan{}, Report{}, nil) {
		t.Fatal("no in-flight should never report new intent")
	}
}
