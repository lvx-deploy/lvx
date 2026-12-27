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

package common

import "testing"

func TestAdvisorySizingBytes_PrefersWeight(t *testing.T) {
	const weight = int64(5_675_987_200)
	const storage = int64(45_408_720_136)
	src := ModelSource{
		Type: ModelSourceTypeHuggingFace,
		HuggingFace: &ModelSourceHuggingFace{
			UsedStorageBytes:     storage,
			EstimatedWeightBytes: weight,
		},
	}
	bytes, signal := src.AdvisorySizingBytes()
	if signal != ModelAdvisorySignalWeight || bytes != weight {
		t.Fatalf("bytes=%d signal=%v", bytes, signal)
	}
}

func TestAdvisorySizingBytes_FallsBackToRepository(t *testing.T) {
	const storage = int64(99)
	src := ModelSource{
		Type: ModelSourceTypeHuggingFace,
		HuggingFace: &ModelSourceHuggingFace{
			UsedStorageBytes: storage,
		},
	}
	bytes, signal := src.AdvisorySizingBytes()
	if signal != ModelAdvisorySignalRepository || bytes != storage {
		t.Fatalf("bytes=%d signal=%v", bytes, signal)
	}
}

func TestAdvisorySizingBytes_NoneWhenEmpty(t *testing.T) {
	if bytes, signal := (ModelSource{}).AdvisorySizingBytes(); signal != ModelAdvisorySignalNone || bytes != 0 {
		t.Fatalf("bytes=%d signal=%v", bytes, signal)
	}
}

func TestAdvisorySizingBytes_WeightAboveRepositorySmall(t *testing.T) {
	weight := storageBytes(31.4)
	storage := storageBytes(8)
	src := ModelSource{
		Type: ModelSourceTypeHuggingFace,
		HuggingFace: &ModelSourceHuggingFace{
			UsedStorageBytes:     storage,
			EstimatedWeightBytes: weight,
		},
	}
	bytes, signal := src.AdvisorySizingBytes()
	if signal != ModelAdvisorySignalWeight || bytes != weight {
		t.Fatalf("bytes=%d signal=%v", bytes, signal)
	}
}

func storageBytes(gib float64) int64 {
	const gibibyte = 1024 * 1024 * 1024
	return int64(gib * gibibyte)
}
