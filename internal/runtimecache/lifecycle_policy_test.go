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

package runtimecache

import (
	"strings"
	"testing"
)

func TestLifecyclePolicyMatches(t *testing.T) {
	desired := LifecyclePolicy()
	tests := []struct {
		name, policy   string
		match, invalid bool
	}{
		{"same", desired, true, false},
		{"description", strings.Replace(desired, "LVX Deploy runtime cache expiration", "custom description", 1), true, false},
		{"different age", strings.Replace(desired, `"countNumber":30`, `"countNumber":31`, 1), false, false},
		{"additional rule", strings.Replace(desired, `}]}`, `},{"rulePriority":2}]}`, 1), false, false},
		{"extra field", strings.Replace(desired, `"rules":`, `"extra":true,"rules":`, 1), false, false},
		{"invalid", `{`, false, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			match, err := LifecyclePolicyMatches(tt.policy)
			if (err != nil) != tt.invalid || match != tt.match {
				t.Fatalf("match=%v error=%v", match, err)
			}
		})
	}
}
