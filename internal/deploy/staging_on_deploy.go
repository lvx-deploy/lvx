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
	"lvx-deploy/internal/types/common"
	"lvx-deploy/internal/types/plan"
	"lvx-deploy/internal/types/state"
)

// ClearStagedOnDeploy materializes plan models from successful integrated image builds,
// then clears ephemeral on_deploy intent on plan assets whose staging or build work is
// already satisfied in state. It reports whether the plan changed.
func ClearStagedOnDeploy(planProj *plan.Project, stateProj *state.Project) bool {
	if planProj == nil || stateProj == nil {
		return false
	}
	changed := false
	if models, materialized := MaterializePlanModelsFromImageBuild(
		planProj.Models, stateProj.Models, planProj.Images,
	); materialized {
		planProj.Models = models
		changed = true
	}
	if ClearStagedModelOnDeploy(planProj.Models, stateProj.Models) {
		changed = true
	}
	if ClearStagedImageOnDeploy(planProj.Images, stateProj.Images) {
		changed = true
	}
	return changed
}

// ClearStagedModelOnDeploy clears on_deploy on plan models whose state status is READY.
// Models with on_deploy DELETE are intentionally left unchanged - their deletion intent
// must survive until deleteModels runs later in the deploy pipeline.
func ClearStagedModelOnDeploy(models []plan.Model, stateModels []state.Model) bool {
	stateMap := make(map[string]state.Model, len(stateModels))
	for _, sm := range stateModels {
		stateMap[sm.ID] = sm
	}
	changed := false
	for i := range models {
		if models[i].OnDeploy == common.ActionDelete {
			continue
		}
		if sm, ok := stateMap[models[i].ID]; ok && sm.Status == state.ModelStatusReady {
			if models[i].OnDeploy != "" {
				models[i].OnDeploy = ""
				changed = true
			}
		}
	}
	return changed
}

// ClearStagedImageOnDeploy clears on_deploy on plan images whose build is READY
// with a matching fingerprint.
func ClearStagedImageOnDeploy(images []plan.Image, stateImages []state.Image) bool {
	stateMap := make(map[string]state.Image, len(stateImages))
	for _, si := range stateImages {
		stateMap[si.ID] = si
	}
	changed := false
	for i := range images {
		if images[i].OnDeploy == common.ActionDelete {
			continue
		}
		si, ok := stateMap[images[i].ID]
		if !ok || images[i].Resolved == nil {
			continue
		}
		if si.Status == state.ImageStatusReady &&
			si.Build.Destination.Fingerprint == images[i].Resolved.Fingerprint {
			if images[i].OnDeploy != "" {
				images[i].OnDeploy = ""
				changed = true
			}
		}
	}
	return changed
}
