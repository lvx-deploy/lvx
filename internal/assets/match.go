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

package assets

import (
	"fmt"

	"lvx-deploy/internal/types/plan"
)

// FindModelByHFResolution returns the first model whose resolved Hugging Face
// repo ID and revision match the given resolution.
func FindModelByHFResolution(models []plan.Model, resolved plan.ModelResolution) *plan.Model {
	repoID := resolved.Source.HFRepoID()
	revision := resolved.Source.HFRevision()
	if repoID == "" || revision == "" {
		return nil
	}

	for i := range models {
		m := &models[i]
		if m.Resolved == nil {
			continue
		}
		if m.Resolved.Source.HFRepoID() == repoID && m.Resolved.Source.HFRevision() == revision {
			return m
		}
	}
	return nil
}

// FindImageByID returns the plan image with the given ID.
func FindImageByID(images []plan.Image, id string) *plan.Image {
	if id == "" {
		return nil
	}
	for i := range images {
		if images[i].ID == id {
			return &images[i]
		}
	}
	return nil
}

// FindImageByFingerprint returns the first image with the fingerprint.
func FindImageByFingerprint(images []plan.Image, fingerprint string) *plan.Image {
	if fingerprint == "" {
		return nil
	}

	for i := range images {
		img := &images[i]
		if img.Resolved != nil && img.Resolved.Fingerprint == fingerprint {
			return img
		}
	}
	return nil
}

// ComponentLabel formats a component for user-facing messages as "name (id)" or "id".
func ComponentLabel(id, name string) string {
	if name != "" {
		return fmt.Sprintf("%s (%s)", name, id)
	}
	return id
}
