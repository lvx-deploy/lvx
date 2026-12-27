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

package model

import (
	"maps"

	"lvx-deploy/internal/modelweights"
	"lvx-deploy/internal/types/common"
)

type hfSafetensorsAPI struct {
	Parameters map[string]int64 `json:"parameters"`
	Total      int64            `json:"total"`
}

type hfRevisionAPIPayload struct {
	SHA         string            `json:"sha"`
	UsedStorage int64             `json:"usedStorage"`
	PipelineTag string            `json:"pipeline_tag"`
	LibraryName string            `json:"library_name"`
	Safetensors *hfSafetensorsAPI `json:"safetensors"`
}

func huggingFaceSourceFromAPI(repoID, revision string, api hfRevisionAPIPayload) *common.ModelSourceHuggingFace {
	hf := &common.ModelSourceHuggingFace{
		RepoID:           repoID,
		Revision:         revision,
		UsedStorageBytes: api.UsedStorage,
		PipelineTag:      api.PipelineTag,
		LibraryName:      api.LibraryName,
	}
	if api.Safetensors == nil || len(api.Safetensors.Parameters) == 0 {
		return hf
	}
	byDtype := maps.Clone(api.Safetensors.Parameters)
	hf.SafetensorsParametersByDtype = byDtype
	if api.Safetensors.Total > 0 {
		hf.SafetensorsParameterTotal = api.Safetensors.Total
	} else {
		hf.SafetensorsParameterTotal = sumParameterCounts(byDtype)
	}
	if weightBytes, ok := modelweights.WeightBytesFromSafetensorsParameters(byDtype); ok {
		hf.EstimatedWeightBytes = weightBytes
	}
	return hf
}

func sumParameterCounts(byDtype map[string]int64) int64 {
	var n int64
	for _, count := range byDtype {
		n += count
	}
	return n
}
