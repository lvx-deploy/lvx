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

package plan

import (
	"testing"

	"lvx-deploy/internal/clioutput"
	"lvx-deploy/internal/clioutput/styles"
	"lvx-deploy/internal/planner"
	"lvx-deploy/internal/types"
	"lvx-deploy/internal/types/common"
	plantypes "lvx-deploy/internal/types/plan"
	"lvx-deploy/internal/types/state"
)

func TestFormatPlanResumeState_ImageBuildFailedGolden(t *testing.T) {
	f := &Formatter{
		diff: &planner.DiffResult{
			Plan: &types.Project{
				ID:   "prj-test",
				Name: "demo",
				Assets: types.ProjectAssets{
					Images: []plantypes.Image{{
						Component: plantypes.Component{ID: "img-1", Name: "tinyll"},
					}},
				},
			},
			State: &types.Project{
				ID:   "prj-test",
				Name: "demo",
				Assets: types.ProjectAssets{
					StateImages: []state.Image{{
						Component: state.Component{ID: "img-1", Name: "tinyll"},
						Status:    state.ImageStatusError,
						Build: state.ImageBuild{
							Status: common.StagingTaskStatusFailed,
							Error:  &common.StagingError{Message: "RunInstances failed: InsufficientInstanceCapacity"},
						},
					}},
				},
			},
		},
		sty: styles.New(false),
	}
	assertPlanResumeGolden(t, "format_resume_state_image_build_failed", f)
}

func TestFormatPlanResumeState_ImageBuildInProgressGolden(t *testing.T) {
	f := &Formatter{
		diff: &planner.DiffResult{
			Plan: &types.Project{ID: "prj-test", Name: "demo"},
			State: &types.Project{
				ID:   "prj-test",
				Name: "demo",
				Assets: types.ProjectAssets{
					StateImages: []state.Image{{
						Component: state.Component{ID: "img-2", Name: "bundle"},
						Status:    state.ImageStatusBuilding,
						Build: state.ImageBuild{
							Status: common.StagingTaskStatusRunning,
							Worker: &common.StagingWorkerSnapshot{InstanceID: "i-abc123"},
						},
					}},
				},
			},
		},
		sty: styles.New(false),
	}
	assertPlanResumeGolden(t, "format_resume_state_image_build_in_progress", f)
}

func TestFormatPlanResumeState_ServiceCreateFailedGolden(t *testing.T) {
	f := &Formatter{
		diff: &planner.DiffResult{
			Plan: &types.Project{ID: "prj-test", Name: "demo"},
			State: &types.Project{
				ID:   "prj-test",
				Name: "demo",
				Services: []types.Service{{
					ID:   "srv-zrwkwsny",
					Plan: types.ServiceConfig{Name: "tiny-s"},
					State: types.ServiceState{
						Status: state.ServiceStatusError,
						DeployJournal: &state.AWSDeployJournal{
							Operation:   state.OperationCreate,
							Status:      state.StatusFailed,
							CurrentStep: types.StepAWSServiceWaitReady,
							Error:       "service startup aborted",
							Resources: map[string]state.AWSDeployResource{
								"asg": {
									ID:     "lvx-srv-zrwkwsny",
									Kind:   "asg",
									Status: state.ResourceStatusPresent,
								},
								"iam_role": {
									Kind:   "iam_role",
									Status: state.ResourceStatusPresent,
								},
							},
						},
					},
				}},
			},
		},
		sty: styles.New(false),
	}
	assertPlanResumeGolden(t, "format_resume_state_service_create_failed", f)
}

func TestFormatPlanResumeState_NetworkEdgeDeleteFailedGolden(t *testing.T) {
	f := &Formatter{
		diff: &planner.DiffResult{
			Plan: &types.Project{ID: "prj-test", Name: "demo"},
			State: &types.Project{
				ID:   "prj-test",
				Name: "demo",
				Network: &types.Network{
					State: types.NetworkState{
						AWS: &types.NetworkStateAWS{
							DeployJournal: &state.AWSDeployJournal{
								Operation:   state.OperationDelete,
								Status:      state.StatusFailed,
								CurrentStep: types.StepAWSDeleteSecurityGroups,
								Error:       "delete security groups failed",
								Resources: map[string]state.AWSDeployResource{
									types.ResourceKeySecGroupALB: {
										ID:     "sg-alb",
										Kind:   "security_group",
										Status: state.ResourceStatusPresent,
									},
								},
							},
						},
					},
				},
			},
		},
		sty: styles.New(false),
	}
	assertPlanResumeGolden(t, "format_resume_state_network_edge_delete_failed", f)
}

func TestFormatPlanResumeState_EndpointWaitingEndpointDNSGolden(t *testing.T) {
	f := &Formatter{
		diff: &planner.DiffResult{
			Plan: &types.Project{ID: "prj-test", Name: "demo"},
			State: &types.Project{
				ID:   "prj-test",
				Name: "demo",
				Endpoints: []types.Endpoint{{
					ID:   "ept-1",
					Plan: types.EndpointConfig{Name: "api"},
					State: state.Endpoint{
						Status:    state.EndpointStatusWaiting,
						WaitingOn: state.EndpointWaitingOnEndpointDNS,
					},
				}},
			},
		},
		sty: styles.New(false),
	}
	assertPlanResumeGolden(t, "format_resume_state_endpoint_waiting_endpoint_dns", f)
}

func TestFormatPlanResumeState_EndpointFailedGolden(t *testing.T) {
	f := &Formatter{
		diff: &planner.DiffResult{
			Plan: &types.Project{ID: "prj-test", Name: "demo"},
			State: &types.Project{
				ID:   "prj-test",
				Name: "demo",
				Endpoints: []types.Endpoint{{
					ID:   "ept-1",
					Plan: types.EndpointConfig{Name: "api"},
					State: state.Endpoint{
						Status: state.EndpointStatusError,
						AWS: &state.EndpointAWS{
							DeployJournal: &state.AWSDeployJournal{
								Operation:   state.OperationCreate,
								Status:      state.StatusFailed,
								CurrentStep: types.StepAWSEndpointListenerRuleCreate,
								Error:       "boom",
							},
						},
					},
				}},
			},
		},
		sty: styles.New(false),
	}
	assertPlanResumeGolden(t, "format_resume_state_endpoint_failed", f)
}

func assertPlanResumeGolden(t *testing.T, name string, f *Formatter) {
	t.Helper()
	if f.sty == nil {
		f.sty = styles.New(false)
	}
	got := f.Format()
	clioutput.AssertDocumentInvariants(t, name, got)
	clioutput.AssertGolden(t, name, got)
}
