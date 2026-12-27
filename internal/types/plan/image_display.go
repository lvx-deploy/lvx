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

package plan

import (
	"fmt"
	"strings"
)

// ImageDisplaySummary returns a one-line human-readable summary of a image bundle.
func ImageDisplaySummary(img Image) string {
	if img.Resolved == nil {
		return ""
	}

	modelPart := imageModelDisplay(img.Resolved.Model)
	runtimePart := imageRuntimeDisplay(img.Resolved.Runtime)
	archPart := ""
	if img.Resolved != nil {
		archPart = strings.TrimSpace(img.Resolved.Architecture)
	}

	parts := make([]string, 0, 3)
	if modelPart != "" {
		parts = append(parts, modelPart)
	}
	if runtimePart != "" {
		parts = append(parts, runtimePart)
	}
	if archPart != "" {
		parts = append(parts, archPart)
	}
	return strings.Join(parts, " / ")
}

func imageModelDisplay(model ImageModelSnapshot) string {
	if repoID := model.Source.HFRepoID(); repoID != "" {
		return repoID
	}
	return strings.TrimSpace(model.Ref)
}

func imageRuntimeDisplay(runtime ImageRuntimeSnapshot) string {
	runtimeType := strings.TrimSpace(string(runtime.Type))
	if runtimeType == "" {
		return ""
	}
	if tag := strings.TrimSpace(runtime.Tag); tag != "" {
		return fmt.Sprintf("%s@%s", runtimeType, tag)
	}
	return runtimeType
}
