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

package key

import (
	"context"

	"fmt"
	"lvx-deploy/internal/types"
)

type updater struct{}

func (u *updater) UpdateComponent(_ context.Context, component *types.Key, editOpts *KeyEditOptions) (*types.Key, error) {
	key := *component

	if editOpts.Name != nil {
		key.Plan.Name = *editOpts.Name
	}

	if editOpts.Desc != nil {
		key.Plan.Desc = *editOpts.Desc
	}

	if editOpts.RateLimitPerMin != nil {
		key.Plan.RateLimitPerMin = *editOpts.RateLimitPerMin
	}

	return &key, nil
}

// ValidateCanUpdate checks if the key can be updated in the project.
// Validates name uniqueness across other keys (excluding the one being edited).
func (u *updater) ValidateCanUpdate(project types.Project, key *types.Key, excludeID string) error {
	if key.Plan.Name == "" {
		return nil // Empty names handled by flag validation
	}

	for _, existing := range project.Keys {
		if existing.ID != excludeID && existing.Plan.Name == key.Plan.Name {
			return fmt.Errorf("a key named %q already exists", key.Plan.Name)
		}
	}
	return nil
}
