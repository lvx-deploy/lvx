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

package defaults

import (
	"os"
	"strings"
)

// ResolveVerboseEnv enables resolve summaries and request lines on model/image add|edit when set to 1 or true.
// Same effect as -v on those commands; does not enable --debug wire dumps.
const ResolveVerboseEnv = "LVX_RESOLVE_VERBOSE"

// ResolveDebugEnv enables resolve wire dumps on model/image add|edit when set to 1 or true.
// Same effect as --debug; does not enable -v summaries.
const ResolveDebugEnv = "LVX_RESOLVE_DEBUG"

// EnvTruthy reports whether the environment variable is set to 1 or true (case-insensitive).
func EnvTruthy(name string) bool {
	v := strings.TrimSpace(os.Getenv(name))
	return v == "1" || strings.EqualFold(v, "true")
}
