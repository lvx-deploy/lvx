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

package inferencepolicy

import (
	"lvx-deploy/internal/types/common"
	"testing"
)

func TestValidateContext(t *testing.T) {
	known := common.ModelSource{HuggingFace: &common.ModelSourceHuggingFace{Config: &common.HFModelConfig{MaxModelLen: 32768}}}
	for _, tc := range []struct {
		source common.ModelSource
		value  int
		fail   bool
	}{
		{known, 0, false}, {known, 32768, false}, {known, 32769, true}, {known, -1, true},
		{common.ModelSource{}, 100000, false},
	} {
		if err := ValidateContext(tc.source, tc.value); (err != nil) != tc.fail {
			t.Fatalf("value %d: %v", tc.value, err)
		}
	}
}
