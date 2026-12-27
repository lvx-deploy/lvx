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

package image

import (
	"fmt"

	"lvx-deploy/internal/assets"
	"lvx-deploy/internal/types"
	"lvx-deploy/internal/types/plan"
)

// DuplicateAddPrompt returns a confirmation prompt when the image duplicates
// an existing asset by build fingerprint.
func (h *Handler) DuplicateAddPrompt(project *types.Project, img plan.Image) (string, bool) {
	if img.Resolved == nil || img.Resolved.Fingerprint == "" {
		return "", false
	}

	existing := assets.FindImageByFingerprint(project.Assets.Images, img.Resolved.Fingerprint)
	if existing == nil {
		return "", false
	}

	return fmt.Sprintf(
		"A image with the same build fingerprint already exists: %s [%s]. Add another copy anyway?",
		assets.ComponentLabel(existing.ID, existing.Name),
		img.Resolved.Fingerprint,
	), true
}
