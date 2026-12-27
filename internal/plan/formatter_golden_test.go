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
	"lvx-deploy/internal/types/plan"
	"lvx-deploy/internal/types/state"
)

func TestFormatPlanWarningsGolden(t *testing.T) {
	f := &Formatter{
		diff: &planner.DiffResult{
			Plan: &types.Project{
				ID:      "prj-test",
				Name:    "demo",
				Network: testPlanNetworkEdge(false),
				Services: []types.Service{{
					ID:       "srv-test1234",
					Plan:     types.ServiceConfig{Name: "api"},
					OnDeploy: common.ActionCreate,
				}},
			},
			State: &types.Project{ID: "prj-test"},
			Services: planner.ServiceDiff{
				ToCreate: []types.Service{{
					ID:   "srv-test1234",
					Plan: types.ServiceConfig{Name: "api"},
				}},
			},
		},
		sty: styles.New(false),
	}
	got := f.Format()
	clioutput.AssertDocumentInvariants(t, "format_warnings", got)
	clioutput.AssertGolden(t, "format_warnings", got)
}

func TestFormatPlanResumeStateGolden(t *testing.T) {
	f := &Formatter{
		diff: &planner.DiffResult{
			Plan: &types.Project{ID: "prj-test", Name: "demo"},
			State: &types.Project{
				ID:   "prj-test",
				Name: "demo",
				Endpoints: []types.Endpoint{{
					ID:   "ept-test1234",
					Plan: types.EndpointConfig{Name: "api"},
					State: state.Endpoint{
						Status:    state.EndpointStatusWaiting,
						WaitingOn: state.EndpointWaitingOnDNSValidation,
					},
				}},
			},
		},
		sty: styles.New(false),
	}
	got := f.Format()
	clioutput.AssertDocumentInvariants(t, "format_resume_state", got)
	clioutput.AssertGolden(t, "format_resume_state", got)
}

func TestFormatPlanNotesPendingGolden(t *testing.T) {
	f := &Formatter{
		diff: &planner.DiffResult{
			Plan: &types.Project{
				ID:   "prj-test",
				Name: "demo",
				Assets: types.ProjectAssets{
					Images: []plan.Image{{Component: plan.ComponentIDName("img-test1234", "sim1")}},
				},
			},
			State: &types.Project{
				ID: "prj-test",
				Assets: types.ProjectAssets{
					StateImages: []state.Image{{
						Component: state.ComponentID("img-test1234"),
						Status:    state.ImageStatusPending,
					}},
				},
			},
			Services: planner.ServiceDiff{
				ToCreate: []types.Service{{
					ID:   "srv-new00001",
					Plan: types.ServiceConfig{Name: "api", ImageID: "img-test1234"},
				}},
			},
		},
		operations: []planner.Operation{{
			Number:        1,
			Total:         1,
			Action:        common.ActionCreate,
			ComponentType: common.ComponentKindService,
			ComponentID:   "srv-new00001",
			ComponentName: "api",
		}},
		sty: styles.New(false),
	}
	got := f.Format()
	clioutput.AssertDocumentInvariants(t, "format_notes_pending", got)
	clioutput.AssertGolden(t, "format_notes_pending", got)
}

func TestFormatPlanDeployPreviewHeaderGolden(t *testing.T) {
	planProj := &types.Project{ID: "prj-test", Name: "demo"}
	stateProj := &types.Project{ID: "prj-test", Name: "demo"}
	key := types.Key{ID: "key-test", Plan: types.KeyConfig{Name: "api"}}
	f := &Formatter{
		diff: &planner.DiffResult{
			Plan:  planProj,
			State: stateProj,
			Keys:  planner.KeyDiff{ToCreate: []types.Key{key}},
		},
		operations: []planner.Operation{{
			Number:        1,
			Total:         1,
			Action:        common.ActionCreate,
			ComponentType: common.ComponentKindKey,
			ComponentID:   "key-test",
			ComponentName: "api",
		}},
		sty: styles.New(false),
	}
	f.WithProductOnlyHeader()
	got := f.Format()
	clioutput.AssertDocumentInvariants(t, "format_deploy_preview_header", got)
	clioutput.AssertGolden(t, "format_deploy_preview_header", got)
}
