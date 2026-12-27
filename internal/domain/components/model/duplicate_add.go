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

package model

import (
	"fmt"

	"lvx-deploy/internal/assets"
	"lvx-deploy/internal/types"
	"lvx-deploy/internal/types/plan"
)

// DuplicateAddPrompt returns a confirmation prompt when the model duplicates an
// existing asset by resolved Hugging Face repo ID and revision.
func (h *Handler) DuplicateAddPrompt(project *types.Project, m plan.Model) (string, bool) {
	if m.Resolved == nil {
		return "", false
	}

	existing := assets.FindModelByHFResolution(project.Assets.Models, *m.Resolved)
	if existing == nil {
		return "", false
	}

	repoID := m.Resolved.Source.HFRepoID()
	revision := m.Resolved.Source.HFRevision()
	return fmt.Sprintf(
		"A model with the same Hugging Face revision already exists: %s [%s@%s]. Add another copy anyway?",
		assets.ComponentLabel(existing.ID, existing.Name),
		repoID,
		revision,
	), true
}
