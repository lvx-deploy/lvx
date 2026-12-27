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
	"lvx-deploy/internal/clioutput/styles"
	"lvx-deploy/internal/planner"
	"lvx-deploy/internal/types"
	"lvx-deploy/internal/types/common"
	plantypes "lvx-deploy/internal/types/plan"
	"lvx-deploy/internal/types/state"
)

func stylesForGolden() *styles.Styles {
	return styles.New(false)
}

func stagingQueueDiff(mdl plantypes.Model) *planner.DiffResult {
	return &planner.DiffResult{
		Plan: &types.Project{
			ID:   "prj-test",
			Name: "lvx-test2",
			Network: &types.Network{
				Plan: types.NetworkConfig{
					Foundation: types.NetworkFoundationConfig{
						Enabled:   true,
						CIDR:      plantypes.DefaultNetworkCIDR,
						ZoneCount: plantypes.DefaultNetworkZoneCount,
					},
				},
			},
			Assets: types.ProjectAssets{
				Models: []plantypes.Model{mdl},
			},
		},
		State: &types.Project{ID: "prj-test", Name: "lvx-test2"},
		Models: planner.ModelDiff{
			ToStage:           []plantypes.Model{mdl},
			NeedsWorkerCreate: true,
		},
	}
}

func multiComponentFormatter(verbose bool) *Formatter {
	srv := types.Service{ID: "srv-test", Plan: types.ServiceConfig{Name: "tinysrv"}}
	ept := types.Endpoint{ID: "ept-test", Plan: types.EndpointConfig{Name: "tinysrv"}}
	key := types.Key{ID: "key-test", Plan: types.KeyConfig{Name: "tinysrv"}}

	return &Formatter{
		diff: &planner.DiffResult{
			Plan: &types.Project{
				ID:       "prj-test",
				Name:     "demo",
				Services: []types.Service{srv},
			},
			State: &types.Project{
				ID:   "prj-test",
				Name: "demo",
				StateProvider: state.ProjectProvider{
					AWS: &state.ProviderAWS{
						Storage: state.Storage{BucketName: "lvx-test-bucket"},
					},
				},
			},
			Services: planner.ServiceDiff{
				ToCreate: []types.Service{srv},
			},
			Endpoints: planner.EndpointDiff{
				ToCreate: []types.Endpoint{ept},
			},
			Keys: planner.KeyDiff{
				ToCreate: []types.Key{key},
			},
		},
		operations: []planner.Operation{
			{
				Number:        1,
				Total:         3,
				Action:        common.ActionCreate,
				ComponentType: common.ComponentKindService,
				ComponentID:   "srv-test",
				ComponentName: "tinysrv",
			},
			{
				Number:        2,
				Total:         3,
				Action:        common.ActionCreate,
				ComponentType: common.ComponentKindEndpoint,
				ComponentID:   "ept-test",
				ComponentName: "tinysrv",
				Component:     ept,
			},
			{
				Number:        3,
				Total:         3,
				Action:        common.ActionCreate,
				ComponentType: common.ComponentKindKey,
				ComponentID:   "key-test",
				ComponentName: "tinysrv",
			},
		},
		verbose: verbose,
		sty:     styles.New(false),
	}
}

// planDiffDocumentFormatter is a minimal pending plan with Plan Diff enabled (model stage + service create).
func planDiffDocumentFormatter() *Formatter {
	mdl := plantypes.Model{
		Component: plantypes.Component{ID: "mdl-test", Name: "hf", OnDeploy: common.ActionStaging},
		Ref:       "org/demo",
	}
	srv := types.Service{
		ID:       "srv-test",
		OnDeploy: common.ActionCreate,
		Plan: types.ServiceConfig{
			Name:    "api",
			ImageID: "img-test",
			Scaling: plantypes.ServiceScaling{MinInstances: 1, MaxInstances: 1},
		},
	}
	return &Formatter{
		entryDiffsEnabled: true,
		diff: &planner.DiffResult{
			Plan: &types.Project{
				ID:       "prj-test",
				Name:     "demo",
				Services: []types.Service{srv},
			},
			State: &types.Project{ID: "prj-test", Name: "demo"},
		},
		operations: []planner.Operation{
			{
				Number:        1,
				Total:         2,
				Action:        common.ActionStaging,
				ComponentType: common.ComponentKindModel,
				ComponentID:   mdl.ID,
				ComponentName: mdl.Name,
				Component:     mdl,
			},
			{
				Number:        2,
				Total:         2,
				Action:        common.ActionCreate,
				ComponentType: common.ComponentKindService,
				ComponentID:   srv.ID,
				ComponentName: srv.Plan.Name,
				Component:     srv,
			},
		},
		sty: styles.New(false),
	}
}
