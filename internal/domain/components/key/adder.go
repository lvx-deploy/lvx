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
	"lvx-deploy/internal/command"
	"lvx-deploy/internal/id"
	"lvx-deploy/internal/repository"
	"lvx-deploy/internal/types"
	"lvx-deploy/internal/types/common"
	"time"
)

type adder struct{}

func (c *adder) AddNew(_ context.Context, addOpts *KeyAddOptions, _ *types.Project) (types.Key, error) {

	repo := repository.New()
	statePrj, planPrj, err := repo.ReadBothProjects()
	if err != nil {
		return types.Key{}, err
	}
	projectPlan, err := repository.MergeProjects(planPrj, statePrj)
	if err != nil {
		return types.Key{}, err
	}

	ept, err := command.ResolveComponentRef(
		projectPlan.Endpoints,
		addOpts.Endpoint,
		func(e types.Endpoint) string { return e.ID },
		func(e types.Endpoint) string { return e.Plan.Name },
		"endpoint",
	)
	if err != nil {
		return types.Key{}, err
	}
	if ept == nil {
		return types.Key{}, fmt.Errorf("endpoint with ID, name, or prefix %q not found in project", addOpts.Endpoint)
	}

	newKey := types.Key{
		ID: id.NewKeyID(),

		Plan: types.KeyConfig{
			Name: addOpts.Name,
			Desc: addOpts.Desc,

			EndpointID:      ept.ID,
			RateLimitPerMin: *addOpts.RateLimitPerMin,
		},
		Meta: common.ComponentMeta{
			CreatedAt: time.Now().UTC(),
		},
	}

	return newKey, nil
}

// ValidateCanAdd checks if the key can be added to the project.
// Validates name uniqueness across existing keys.
func (c *adder) ValidateCanAdd(project types.Project, key types.Key) error {
	if key.Plan.Name == "" {
		return nil // Empty names handled by flag validation
	}

	for _, existing := range project.Keys {
		if existing.Plan.Name == key.Plan.Name {
			return fmt.Errorf("a key named %q already exists", key.Plan.Name)
		}
	}
	return nil
}
