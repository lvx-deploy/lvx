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

import (
	"maps"
	"slices"
)

// RuntimeArgs maps each long option to its opaque value. An empty string
// represents a standalone switch. Never split a value into multiple arguments.
type RuntimeArgs map[string]string

// Argv also supplies the canonical order for image fingerprinting.
func (args RuntimeArgs) Argv() []string {
	var out []string
	for _, key := range slices.Sorted(maps.Keys(args)) {
		arg := "--" + key
		if value := args[key]; value != "" {
			arg += "=" + value
		}
		out = append(out, arg)
	}
	return out
}
