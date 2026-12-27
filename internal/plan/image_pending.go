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
	"fmt"
	"strings"

	"lvx-deploy/internal/staging/readiness"
	"lvx-deploy/internal/types/plan"
	"lvx-deploy/internal/types/state"
)

func imagePendingDeps(
	img plan.Image,
	planModels map[string]plan.Model,
	stateModels map[string]state.Model,
) []string {
	var pending []string

	if !imageBuildModelReady(img, stateModels) {
		if dep := assetPendingLabel("model", img.ModelID, planModels, stateModels); dep != "" {
			pending = append(pending, dep)
		}
	}
	if dep := imageRuntimePendingLabel(img); dep != "" {
		pending = append(pending, dep)
	}
	return pending
}

func imageRuntimePendingLabel(img plan.Image) string {
	if img.Resolved == nil || img.Resolved.Runtime.Digest == "" {
		return "runtime snapshot (missing digest)"
	}
	return ""
}

func assetPendingLabel(kind, id string, planModels map[string]plan.Model, stateModels map[string]state.Model) string {
	if id == "" {
		return ""
	}
	sm, ok := stateModels[id]
	if ok && sm.Status == state.ModelStatusReady {
		return ""
	}
	status := "PENDING"
	if ok {
		status = string(sm.Status)
	}
	label := componentLabel(id, planModelName(planModels, id))
	return fmt.Sprintf("%s %s (%s)", kind, label, status)
}

func planModelName(models map[string]plan.Model, id string) string {
	if m, ok := models[id]; ok && m.Name != "" {
		return m.Name
	}
	return ""
}

func componentLabel(id, name string) string {
	if name != "" {
		return fmt.Sprintf("%s (%s)", name, id)
	}
	return id
}

func imageBlockedNote(img plan.Image, pending []string) string {
	name := img.Name
	if name == "" {
		name = img.ID
	}
	return fmt.Sprintf(
		"Image %s (%s) build pending - waiting for %s",
		name,
		img.ID,
		strings.Join(pending, " and "),
	)
}

func planModelMap(models []plan.Model) map[string]plan.Model {
	m := make(map[string]plan.Model, len(models))
	for _, model := range models {
		m[model.ID] = model
	}
	return m
}

func stateModelMap(models []state.Model) map[string]state.Model {
	m := make(map[string]state.Model, len(models))
	for _, model := range models {
		m[model.ID] = model
	}
	return m
}

func stateModelsFromMap(models map[string]state.Model) []state.Model {
	if len(models) == 0 {
		return nil
	}
	out := make([]state.Model, 0, len(models))
	for _, model := range models {
		out = append(out, model)
	}
	return out
}

func imageBuildModelReady(img plan.Image, stateModels map[string]state.Model) bool {
	return readiness.ImageBuildModelReady(img, stateModelsFromMap(stateModels))
}
