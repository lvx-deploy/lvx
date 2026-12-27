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

package cli

import (
	"os"
	"path/filepath"
	"strings"
)

// IsDevMode detects if the CLI is running via 'go run' (development mode)
// versus a compiled binary (production mode).
func IsDevMode() bool {
	executable, err := os.Executable()
	if err != nil {
		return false
	}

	base := filepath.Base(executable)
	dir := filepath.Dir(executable)

	if strings.Contains(dir, "go-build") {
		return true
	}

	if base == "exe" || strings.HasPrefix(base, "go_build_") || strings.HasPrefix(base, "go-build") {
		return true
	}

	return false
}

// DisplayInvocation is the product command name in formatted user documents and hints.
const DisplayInvocation = "lvx"

// GetInvocation returns the appropriate CLI command prefix for copy-paste when running the CLI locally.
// Returns "go run ." in dev mode, "lvx" in production.
func GetInvocation() string {
	if IsDevMode() {
		return "go run ."
	}
	return DisplayInvocation
}
