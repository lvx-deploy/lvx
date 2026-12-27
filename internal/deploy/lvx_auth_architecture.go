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

package deploy

import (
	"fmt"
	"strings"

	"lvx-deploy/internal/types/plan"
)

// RequiredLvxAuthArchitectures returns the unique Go architectures needed by
// the image-build workers that will bake lvx-auth into launch images.
func RequiredLvxAuthArchitectures(images []plan.Image) ([]string, error) {
	required := make(map[string]bool, 2)
	for _, image := range images {
		if image.Resolved == nil {
			return nil, fmt.Errorf("image %s has no resolved CPU architecture", imageLabel(image))
		}
		architecture := strings.ToLower(strings.TrimSpace(image.Resolved.Architecture))
		switch architecture {
		case "x86_64", "amd64":
			required["amd64"] = true
		case "arm64", "aarch64":
			required["arm64"] = true
		case "":
			return nil, fmt.Errorf("image %s has no resolved CPU architecture", imageLabel(image))
		default:
			return nil, fmt.Errorf("image %s has unsupported CPU architecture %q", imageLabel(image), architecture)
		}
	}

	architectures := make([]string, 0, len(required))
	for _, architecture := range []string{"amd64", "arm64"} {
		if required[architecture] {
			architectures = append(architectures, architecture)
		}
	}
	return architectures, nil
}

func imageLabel(image plan.Image) string {
	if name := strings.TrimSpace(image.Name); name != "" && strings.TrimSpace(image.ID) != "" {
		return fmt.Sprintf("%s (%s)", name, image.ID)
	}
	if name := strings.TrimSpace(image.Name); name != "" {
		return name
	}
	if id := strings.TrimSpace(image.ID); id != "" {
		return id
	}
	return "<unknown>"
}
