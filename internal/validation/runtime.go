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

package validation

import (
	"fmt"
	"lvx-deploy/internal/catalog"
	"regexp"
	"strings"
)

// NormalizeRuntimeCatalogRef converts image-add runtime syntax to catalog ref syntax.
// Examples: "vllm@0.26.0" -> "vllm:v0.26.0", "vllm:v0.26.0" -> unchanged.
func NormalizeRuntimeCatalogRef(ref string) string {
	id, version := parseRuntimeWithVersion(ref)
	if version == "" {
		if i := strings.Index(ref, ":"); i >= 0 {
			return ref
		}
		return ref
	}

	if version != "latest" && !isDigest(version) && !strings.HasPrefix(version, "v") {
		version = "v" + version
	}
	return id + ":" + version
}

// parseRuntimeWithVersion splits a runtime string into ID and version.
// Examples: "vllm@0.8.3" -> ("vllm", "0.8.3"), "vllm" -> ("vllm", "")
// Uses @ for version separator on CLI input (e.g. vllm@v0.26.0).
func parseRuntimeWithVersion(runtime string) (id string, version string) {
	for i := 0; i < len(runtime); i++ {
		if runtime[i] == '@' {
			return runtime[:i], runtime[i+1:]
		}
	}
	return runtime, ""
}

func isDigest(version string) bool {
	return len(version) > 7 && version[:7] == "sha256:"
}

func formatRuntimeList(runtimes []string) string {
	return TruncateList(runtimes)
}

// RuntimeRef validates a catalog runtime ref for image --runtime (after NormalizeRuntimeCatalogRef).
// Accepts "runtimeID" or "runtimeID:tag" where tag is semver or latest. Digest pinning is not accepted here.
// Examples: "vllm", "vllm:v0.9.0"
func RuntimeRef(ref string) error {
	if ref == "" {
		return fmt.Errorf("runtime source argument is required")
	}

	runtimeID := ref
	tag := ""
	if i := strings.Index(ref, ":"); i >= 0 {
		runtimeID = ref[:i]
		tag = ref[i+1:]
	}

	if !catalog.IsCatalogRuntime(runtimeID) {
		return fmt.Errorf(
			"runtime %q is not supported. Supported runtimes: %s",
			runtimeID,
			formatRuntimeList(catalog.RuntimeNames()),
		)
	}

	if tag != "" && tag != "latest" {
		if !runtimeVersionTagPattern.MatchString(tag) {
			return fmt.Errorf(
				"runtime tag %q must be a valid version tag (e.g. v0.9.0, 0.9.0) or latest, or omitted for the recommended default",
				tag,
			)
		}
	}

	return nil
}

// runtimeVersionTagPattern matches valid version tag strings:
// optional leading 'v', then digits, dots, and hyphens (e.g. "0.8.5", "v0.20.0", "0.8.5-rc1").
var runtimeVersionTagPattern = regexp.MustCompile(`^v?[0-9]+(\.[0-9]+)*(-[a-zA-Z0-9]+)*$`)
