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

package readiness

import (
	"lvx-deploy/internal/types/common"
	"lvx-deploy/internal/types/plan"
	"lvx-deploy/internal/types/state"
)

// ImageBuildModelReady reports whether an image's model input is satisfied for build:
// either the linked model is READY in state, or the image carries HF metadata for
// integrated acquisition during the build worker.
func ImageBuildModelReady(img plan.Image, stateModels []state.Model) bool {
	if img.ModelID != "" {
		for _, sm := range stateModels {
			if sm.ID == img.ModelID && sm.Status == state.ModelStatusReady {
				return true
			}
		}
	}
	if img.Resolved != nil && img.Resolved.Model.Source.BuildContentKey() != "" && img.ModelID != "" {
		return true
	}
	return false
}

// ImageBuildRuntimeReady reports whether an image embeds a digest-pinned runtime snapshot.
func ImageBuildRuntimeReady(img plan.Image) bool {
	return img.Resolved != nil && img.Resolved.Runtime.Digest != ""
}

// ModelCoveredByImageBuild reports whether a pending image build will acquire the model
// instead of requiring a separate model staging worker. A settled READY image does not
// cover a model that later becomes unready (for example, when its staging manifest is
// missing); only an image that will actually build may suppress explicit model staging.
func ModelCoveredByImageBuild(
	pm plan.Model,
	images []plan.Image,
	stateModels []state.Model,
	stateImages []state.Image,
) bool {
	for _, sm := range stateModels {
		if sm.ID == pm.ID && sm.Status == state.ModelStatusReady {
			return false
		}
	}
	stateImageMap := make(map[string]state.Image, len(stateImages))
	for _, si := range stateImages {
		stateImageMap[si.ID] = si
	}
	for _, img := range images {
		if img.OnDeploy == common.ActionDelete || img.ModelID != pm.ID || img.Resolved == nil {
			continue
		}
		si, exists := stateImageMap[img.ID]
		pending := img.OnDeploy == common.ActionCreate || img.OnDeploy == common.ActionUpdate ||
			!exists || si.Status != state.ImageStatusReady
		if !pending {
			continue
		}
		if img.Resolved.Model.Source.BuildContentKey() != "" {
			return true
		}
	}
	return false
}
