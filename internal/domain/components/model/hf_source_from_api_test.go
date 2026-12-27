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
	"testing"
)

func TestHuggingFaceSourceFromAPI_WanLike(t *testing.T) {
	const params = int64(1_418_996_800)
	hf := huggingFaceSourceFromAPI("Wan-AI/Wan2.1-T2V-1.3B-Diffusers", "abc", hfRevisionAPIPayload{
		UsedStorage: 45408720136,
		PipelineTag: "text-to-video",
		LibraryName: "diffusers",
		Safetensors: &hfSafetensorsAPI{
			Parameters: map[string]int64{"F32": params},
			Total:      params,
		},
	})
	if hf.UsedStorageBytes != 45408720136 {
		t.Fatalf("storage = %d", hf.UsedStorageBytes)
	}
	if hf.SafetensorsParameterTotal != params {
		t.Fatalf("total = %d", hf.SafetensorsParameterTotal)
	}
	if hf.EstimatedWeightBytes != params*4 {
		t.Fatalf("weight bytes = %d", hf.EstimatedWeightBytes)
	}
	if hf.PipelineTag != "text-to-video" || hf.LibraryName != "diffusers" {
		t.Fatalf("pipeline=%q library=%q", hf.PipelineTag, hf.LibraryName)
	}
}

func TestHuggingFaceSourceFromAPI_UnknownDtypeOmitsWeight(t *testing.T) {
	hf := huggingFaceSourceFromAPI("org/model", "abc", hfRevisionAPIPayload{
		Safetensors: &hfSafetensorsAPI{
			Parameters: map[string]int64{"U3": 1000},
			Total:      1000,
		},
	})
	if hf.EstimatedWeightBytes != 0 {
		t.Fatalf("weight bytes = %d", hf.EstimatedWeightBytes)
	}
	if len(hf.SafetensorsParametersByDtype) != 1 {
		t.Fatalf("by_dtype = %v", hf.SafetensorsParametersByDtype)
	}
}

func TestHuggingFaceSourceFromAPI_NoSafetensors(t *testing.T) {
	hf := huggingFaceSourceFromAPI("org/model", "abc", hfRevisionAPIPayload{UsedStorage: 99})
	if hf.EstimatedWeightBytes != 0 || hf.SafetensorsParameterTotal != 0 {
		t.Fatalf("hf = %+v", hf)
	}
}
