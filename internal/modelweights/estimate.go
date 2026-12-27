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

// WeightBytesFromSafetensorsParameters sums parameter counts by dtype into an estimated
// serialized tensor weight size. Returns ok=false when the map is empty, any count is
// invalid, or any dtype is unknown (all-or-nothing).
func WeightBytesFromSafetensorsParameters(byDtype map[string]int64) (bytes int64, ok bool) {
	if len(byDtype) == 0 {
		return 0, false
	}
	var total int64
	for dtype, count := range byDtype {
		if count <= 0 {
			return 0, false
		}
		width, known := safetensorsDtypeBytes(dtype)
		if !known {
			return 0, false
		}
		total += count * int64(width)
	}
	if total <= 0 {
		return 0, false
	}
	return total, true
}

// safetensorsDtypeBytes returns the serialized element width for Hugging Face safetensors
// dtype labels returned in Hub API safetensors.parameters.
func safetensorsDtypeBytes(dtype string) (width int, ok bool) {
	switch dtype {
	case "F64":
		return 8, true
	case "F32":
		return 4, true
	case "F16", "BF16":
		return 2, true
	case "I64":
		return 8, true
	case "I32":
		return 4, true
	case "I16":
		return 2, true
	case "I8", "U8":
		return 1, true
	case "BOOL":
		// Safetensors stores one byte per bool in the serialized header layout.
		return 1, true
	default:
		return 0, false
	}
}
