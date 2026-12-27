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
	"strings"
	"time"

	"lvx-deploy/internal/types/common"
	"lvx-deploy/internal/types/plan"
	"lvx-deploy/internal/types/state"
)

// MaterializePlanModelsFromImageBuild upserts plan models for integrated Hugging Face
// image builds whose weights are READY in state but not yet declared in the plan.
func MaterializePlanModelsFromImageBuild(
	models []plan.Model,
	stateModels []state.Model,
	images []plan.Image,
) ([]plan.Model, bool) {
	planByID := make(map[string]struct{}, len(models))
	for _, m := range models {
		planByID[m.ID] = struct{}{}
	}
	stateByID := make(map[string]state.Model, len(stateModels))
	for _, sm := range stateModels {
		stateByID[sm.ID] = sm
	}

	changed := false
	for _, img := range images {
		if img.OnDeploy == common.ActionDelete {
			continue
		}
		if img.ModelID == "" || img.Resolved == nil {
			continue
		}
		if img.Resolved.Model.Source.BuildContentKey() == "" {
			continue
		}
		if _, exists := planByID[img.ModelID]; exists {
			continue
		}
		sm, ok := stateByID[img.ModelID]
		if !ok || sm.Status != state.ModelStatusReady {
			continue
		}

		pm := planModelFromImageBuild(img, sm)
		models = append(models, pm)
		planByID[img.ModelID] = struct{}{}
		changed = true
	}
	return models, changed
}

func planModelFromImageBuild(img plan.Image, sm state.Model) plan.Model {
	snapshot := img.Resolved.Model
	ref := strings.TrimSpace(snapshot.Ref)
	if ref == "" {
		ref = sm.Source.HFRepoID()
	}

	source := snapshot.Source
	if source.BuildContentKey() == "" {
		source = sm.Source
	}

	resolvedAt := time.Now().UTC()
	if sm.Staging.CompletedAt != nil {
		resolvedAt = *sm.Staging.CompletedAt
	}
	meta := sm.Meta
	if meta.CreatedAt.IsZero() {
		meta.CreatedAt = time.Now().UTC()
	}

	return plan.Model{
		Component: plan.Component{
			ID:   img.ModelID,
			Meta: meta,
		},
		Ref: ref,
		Resolved: &plan.ModelResolution{
			Source:     source,
			ResolvedAt: resolvedAt,
		},
	}
}
