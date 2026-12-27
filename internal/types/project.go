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

package types

import (
	"lvx-deploy/internal/types/common"
	"lvx-deploy/internal/types/plan"
	"lvx-deploy/internal/types/state"
)

// Project is the merged runtime representation used by the orchestrator, planner,
// and command layer. It is never serialized directly; the repository layer
// converts between plan.Project/state.Project (serialization) and Project (runtime).
type Project struct {
	// ModelStagingWorkerType is an invocation-only choice, never persisted in plan/state.
	ModelStagingWorkerType  string
	ModelStagingWorkerVCPUs int
	ID                      string
	OnDeploy                common.Action
	Name                    string
	Desc                    string

	Provider      plan.Provider
	Credentials   plan.Credentials
	StateProvider state.ProjectProvider

	Assets ProjectAssets

	Network *Network

	Services  []Service
	Endpoints []Endpoint
	Keys      []Key

	Meta common.ProjectMeta `json:"meta" yaml:"meta"`
}

// ProjectAssets holds the reusable assets (models, images) for the project.
type ProjectAssets struct {
	Models []plan.Model
	Images []plan.Image

	StateModels []state.Model
	StateImages []state.Image
}
