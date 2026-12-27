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

package modelweights

import "testing"

func TestWeightBytesFromSafetensorsParameters_F32Wan(t *testing.T) {
	const params = int64(1_418_996_800)
	got, ok := WeightBytesFromSafetensorsParameters(map[string]int64{"F32": params})
	if !ok {
		t.Fatal("expected ok")
	}
	want := params * 4
	if got != want {
		t.Fatalf("bytes = %d, want %d", got, want)
	}
}

func TestWeightBytesFromSafetensorsParameters_BF16(t *testing.T) {
	const params = int64(1_235_814_400)
	got, ok := WeightBytesFromSafetensorsParameters(map[string]int64{"BF16": params})
	if !ok {
		t.Fatal("expected ok")
	}
	if got != params*2 {
		t.Fatalf("bytes = %d", got)
	}
}

func TestWeightBytesFromSafetensorsParameters_F16(t *testing.T) {
	got, ok := WeightBytesFromSafetensorsParameters(map[string]int64{"F16": 1000})
	if !ok || got != 2000 {
		t.Fatalf("got %d ok=%v", got, ok)
	}
}

func TestWeightBytesFromSafetensorsParameters_MixedDtype(t *testing.T) {
	got, ok := WeightBytesFromSafetensorsParameters(map[string]int64{
		"F32": 100,
		"I64": 10,
	})
	if !ok {
		t.Fatal("expected ok")
	}
	want := int64(100*4 + 10*8)
	if got != want {
		t.Fatalf("bytes = %d, want %d", got, want)
	}
}

func TestWeightBytesFromSafetensorsParameters_UnknownDtype(t *testing.T) {
	if _, ok := WeightBytesFromSafetensorsParameters(map[string]int64{"U3": 100}); ok {
		t.Fatal("expected unknown dtype to fail")
	}
	if _, ok := WeightBytesFromSafetensorsParameters(map[string]int64{
		"F32": 100,
		"U3":  1,
	}); ok {
		t.Fatal("expected mixed unknown dtype to fail all-or-nothing")
	}
}

func TestWeightBytesFromSafetensorsParameters_MissingOrInvalid(t *testing.T) {
	if _, ok := WeightBytesFromSafetensorsParameters(nil); ok {
		t.Fatal("expected empty map to fail")
	}
	if _, ok := WeightBytesFromSafetensorsParameters(map[string]int64{}); ok {
		t.Fatal("expected empty map to fail")
	}
	if _, ok := WeightBytesFromSafetensorsParameters(map[string]int64{"F32": 0}); ok {
		t.Fatal("expected zero count to fail")
	}
	if _, ok := WeightBytesFromSafetensorsParameters(map[string]int64{"F32": -1}); ok {
		t.Fatal("expected negative count to fail")
	}
}

func TestWeightBytesFromSafetensorsParameters_BOOL(t *testing.T) {
	got, ok := WeightBytesFromSafetensorsParameters(map[string]int64{"BOOL": 512})
	if !ok || got != 512 {
		t.Fatalf("got %d ok=%v", got, ok)
	}
}
