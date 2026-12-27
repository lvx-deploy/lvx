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

package planstate

import (
	"lvx-deploy/internal/types/common"
	"lvx-deploy/internal/types/plan"
	"lvx-deploy/internal/types/state"
)

// StagingModel builds a STAGING state model from a resolved plan model.
func StagingModel(m plan.Model) (state.Model, bool) {
	seed, ok := m.StagingModelSeed()
	if !ok {
		return state.Model{}, false
	}
	return state.Model{
		Component: state.Component{Name: seed.Name, ID: seed.ID},
		Status:    state.ModelStatusStaging,
		Source:    modelSourceFromSeed(seed),
	}, true
}

// StagingImage builds a BUILDING state image from a resolved plan image.
func StagingImage(img plan.Image) (state.Image, bool) {
	seed, ok := img.StagingImageSeed()
	if !ok {
		return state.Image{}, false
	}
	return state.Image{
		Component:    state.Component{Name: seed.Name, ID: seed.ID},
		ModelID:      seed.ModelID,
		InstanceType: seed.InstanceType,
		BundleName:   seed.BundleName,
		Status:       state.ImageStatusBuilding,
	}, true
}

func modelSourceFromSeed(seed plan.StagingModelSeed) common.ModelSource {
	if seed.SourceType != string(common.ModelSourceTypeHuggingFace) {
		return common.ModelSource{}
	}
	if seed.HFRepoID == "" || seed.HFRevision == "" {
		return common.ModelSource{}
	}
	return common.ModelSource{
		Type: common.ModelSourceTypeHuggingFace,
		HuggingFace: &common.ModelSourceHuggingFace{
			RepoID:   seed.HFRepoID,
			Revision: seed.HFRevision,
		},
	}
}
