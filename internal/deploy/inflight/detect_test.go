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

	"lvx-deploy/internal/types"
	"lvx-deploy/internal/types/common"
	"lvx-deploy/internal/types/plan"
	"lvx-deploy/internal/types/state"
)

func TestDetectInFlight(t *testing.T) {
	tests := []struct {
		name                         string
		project                      *types.Project
		wantAny                      bool
		wantImages                   int
		wantModels                   int
		wantServices                 int
		wantDeletingServices         int
		wantOrphanWorker             bool
		wantFirstImageName           string
		wantFirstModelName           string
		wantFirstServiceName         string
		wantFirstDeletingServiceName string
	}{
		{
			name:    "nil project",
			project: nil,
			wantAny: false,
		},
		{
			name:    "empty project",
			project: &types.Project{},
			wantAny: false,
		},
		{
			name: "image building placeholder without task is idle",
			project: &types.Project{
				Assets: types.ProjectAssets{
					Images: []plan.Image{{
						Component: plan.Component{ID: "img-11111111", Name: "tiny"},
					}},
					StateImages: []state.Image{{
						Component: state.ComponentID("img-11111111"),
						Status:    state.ImageStatusBuilding,
					}},
				},
			},
			wantAny: false,
		},
		{
			name: "image build task running",
			project: &types.Project{
				Assets: types.ProjectAssets{
					Images: []plan.Image{{
						Component: plan.Component{ID: "img-11111111", Name: "tiny"},
					}},
					StateImages: []state.Image{{
						Component: state.ComponentID("img-11111111"),
						Status:    state.ImageStatusBuilding,
						Build: state.ImageBuild{
							Status: common.StagingTaskStatusRunning,
							Worker: &common.StagingWorkerSnapshot{
								InstanceID: "i-build",
								Status:     common.StagingWorkerStatusRunning,
							},
						},
					}},
				},
			},
			wantAny:            true,
			wantImages:         1,
			wantFirstImageName: "tiny",
		},
		{
			name: "model staging placeholder without task is idle",
			project: &types.Project{
				Assets: types.ProjectAssets{
					Models: []plan.Model{{
						Component: plan.Component{ID: "mdl-22222222", Name: "hf-model"},
					}},
					StateModels: []state.Model{{
						Component: state.ComponentID("mdl-22222222"),
						Status:    state.ModelStatusStaging,
					}},
				},
			},
			wantAny: false,
		},
		{
			name: "model staging task running",
			project: &types.Project{
				Assets: types.ProjectAssets{
					Models: []plan.Model{{
						Component: plan.Component{ID: "mdl-22222222", Name: "hf-model"},
					}},
					StateModels: []state.Model{{
						Component: state.ComponentID("mdl-22222222"),
						Status:    state.ModelStatusStaging,
						Staging: state.ModelStaging{
							Status: common.StagingTaskStatusRunning,
						},
					}},
				},
			},
			wantAny:            true,
			wantModels:         1,
			wantFirstModelName: "hf-model",
		},
		{
			name: "model staging task on state",
			project: &types.Project{
				Assets: types.ProjectAssets{
					StateModels: []state.Model{{
						Component: state.ComponentID("mdl-33333333"),
						Status:    state.ModelStatusReady,
						Staging: state.ModelStaging{
							Status: common.StagingTaskStatusRunning,
						},
					}},
				},
			},
			wantAny:    true,
			wantModels: 1,
		},
		{
			name: "queued model staging task in project queue",
			project: &types.Project{
				StateProvider: state.ProjectProvider{
					AWS: &state.ProviderAWS{
						TempEC2Workers: state.StagingWorkers{
							ModelStaging: common.StagingQueue{
								Tasks: []common.StagingTask{{
									ModelID: "mdl-44444444",
									Status:  common.StagingTaskStatusQueued,
								}},
							},
						},
					},
				},
			},
			wantAny:    true,
			wantModels: 1,
		},
		{
			name: "running staging worker without model id",
			project: &types.Project{
				StateProvider: state.ProjectProvider{
					AWS: &state.ProviderAWS{
						TempEC2Workers: state.StagingWorkers{
							ModelStaging: common.StagingQueue{
								Worker: &common.StagingWorkerSnapshot{
									InstanceID: "i-abc",
									Status:     common.StagingWorkerStatusRunning,
								},
							},
						},
					},
				},
			},
			wantAny:          true,
			wantOrphanWorker: true,
		},
		{
			name: "service deploying",
			project: &types.Project{
				Services: []types.Service{{
					ID: "srv-55555555",
					Plan: types.ServiceConfig{
						Name: "api",
					},
					State: types.ServiceState{
						Status: state.ServiceStatusDeploying,
					},
				}},
			},
			wantAny:              true,
			wantServices:         1,
			wantFirstServiceName: "api",
		},
		{
			name: "service deleting",
			project: &types.Project{Services: []types.Service{{
				ID:    "srv-delete1",
				Plan:  types.ServiceConfig{Name: "old-api"},
				State: types.ServiceState{Status: state.ServiceStatusDeleting},
			}}},
			wantAny:                      true,
			wantDeletingServices:         1,
			wantFirstDeletingServiceName: "old-api",
		},
		{
			name: "running service delete journal",
			project: &types.Project{Services: []types.Service{{
				ID: "srv-delete2",
				State: types.ServiceState{
					Status:        state.ServiceStatusActive,
					DeployJournal: &state.AWSDeployJournal{Operation: state.OperationDelete, Status: state.StatusRunning},
				},
			}}},
			wantAny:                      true,
			wantDeletingServices:         1,
			wantFirstDeletingServiceName: "srv-delete2",
		},
		{
			name: "idle settled state",
			project: &types.Project{
				Assets: types.ProjectAssets{
					StateImages: []state.Image{{
						Component: state.ComponentID("img-66666666"),
						Status:    state.ImageStatusReady,
					}},
					StateModels: []state.Model{{
						Component: state.ComponentID("mdl-77777777"),
						Status:    state.ModelStatusReady,
					}},
				},
				Services: []types.Service{{
					ID: "srv-88888888",
					State: types.ServiceState{
						Status: state.ServiceStatusActive,
					},
				}},
				StateProvider: state.ProjectProvider{
					AWS: &state.ProviderAWS{
						TempEC2Workers: state.StagingWorkers{
							ModelStaging: common.StagingQueue{
								Worker: &common.StagingWorkerSnapshot{
									InstanceID: "i-stopped",
									Status:     common.StagingWorkerStatusStopped,
								},
							},
						},
					},
				},
			},
			wantAny: false,
		},
		{
			name: "dedupes model from status and queue",
			project: &types.Project{
				Assets: types.ProjectAssets{
					StateModels: []state.Model{{
						Component: state.ComponentID("mdl-99999999"),
						Status:    state.ModelStatusStaging,
					}},
				},
				StateProvider: state.ProjectProvider{
					AWS: &state.ProviderAWS{
						TempEC2Workers: state.StagingWorkers{
							ModelStaging: common.StagingQueue{
								Tasks: []common.StagingTask{{
									ModelID: "mdl-99999999",
									Status:  common.StagingTaskStatusRunning,
								}},
							},
						},
					},
				},
			},
			wantAny:    true,
			wantModels: 1,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := DetectInFlight(tt.project)
			if got.Any() != tt.wantAny {
				t.Fatalf("Any() = %v, want %v", got.Any(), tt.wantAny)
			}
			if len(got.ImageBuilds) != tt.wantImages {
				t.Fatalf("ImageBuilds = %d, want %d: %+v", len(got.ImageBuilds), tt.wantImages, got.ImageBuilds)
			}
			if len(got.ModelStaging) != tt.wantModels {
				t.Fatalf("ModelStaging = %d, want %d: %+v", len(got.ModelStaging), tt.wantModels, got.ModelStaging)
			}
			if len(got.ServicesBootstrapping) != tt.wantServices {
				t.Fatalf("ServicesBootstrapping = %d, want %d: %+v", len(got.ServicesBootstrapping), tt.wantServices, got.ServicesBootstrapping)
			}
			if len(got.ServicesDeleting) != tt.wantDeletingServices {
				t.Fatalf("ServicesDeleting = %d, want %d: %+v", len(got.ServicesDeleting), tt.wantDeletingServices, got.ServicesDeleting)
			}
			if got.ModelStagingWorkers != tt.wantOrphanWorker {
				t.Fatalf("ModelStagingWorkers = %v, want %v", got.ModelStagingWorkers, tt.wantOrphanWorker)
			}
			if tt.wantImages > 0 && got.ImageBuilds[0].Name != tt.wantFirstImageName {
				t.Fatalf("first image name = %q, want %q", got.ImageBuilds[0].Name, tt.wantFirstImageName)
			}
			if tt.wantModels > 0 && tt.wantFirstModelName != "" && got.ModelStaging[0].Name != tt.wantFirstModelName {
				t.Fatalf("first model name = %q, want %q", got.ModelStaging[0].Name, tt.wantFirstModelName)
			}
			if tt.wantServices > 0 && got.ServicesBootstrapping[0].Name != tt.wantFirstServiceName {
				t.Fatalf("first service name = %q, want %q", got.ServicesBootstrapping[0].Name, tt.wantFirstServiceName)
			}
			if tt.wantDeletingServices > 0 && got.ServicesDeleting[0].Name != tt.wantFirstDeletingServiceName {
				t.Fatalf("first deleting service name = %q, want %q", got.ServicesDeleting[0].Name, tt.wantFirstDeletingServiceName)
			}
			if tt.wantImages > 0 && got.ImageBuilds[0].Kind != KindImageBuild {
				t.Fatalf("image kind = %q", got.ImageBuilds[0].Kind)
			}
			if tt.wantModels > 0 && got.ModelStaging[0].Kind != KindModelStaging {
				t.Fatalf("model kind = %q", got.ModelStaging[0].Kind)
			}
			if tt.wantServices > 0 && got.ServicesBootstrapping[0].Kind != KindServiceBootstrap {
				t.Fatalf("service kind = %q", got.ServicesBootstrapping[0].Kind)
			}
			if tt.wantDeletingServices > 0 && got.ServicesDeleting[0].Kind != KindServiceDelete {
				t.Fatalf("deleting service kind = %q", got.ServicesDeleting[0].Kind)
			}
		})
	}
}
