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

package endpoint

import (
	"context"
	"fmt"

	"lvx-deploy/internal/defaults"
	"lvx-deploy/internal/flags"
	"lvx-deploy/internal/repository"
	"lvx-deploy/internal/types"
	"lvx-deploy/internal/validation"
)

type updater struct{}

func (u *updater) UpdateComponent(_ context.Context, component *types.Endpoint, editOpts *EndpointEditOptions) (*types.Endpoint, error) {
	endpoint := *component

	if endpointDeployed(endpoint) && (editOpts.Hostname != nil || editOpts.PathPrefix != nil) {
		return nil, fmt.Errorf(
			"endpoint hostname and path prefix cannot be changed after deploy; only name and description can be edited",
		)
	}

	if editOpts.Name != nil {
		endpoint.Plan.Name = *editOpts.Name
	}

	if editOpts.Desc != nil {
		endpoint.Plan.Desc = *editOpts.Desc
	}

	if editOpts.Hostname != nil {
		endpoint.Plan.Hostname = *editOpts.Hostname
	}

	if editOpts.PathPrefix != nil {
		if *editOpts.PathPrefix == "" {
			endpoint.Plan.PathPrefix = defaults.EndpointPathPrefix
		} else {
			endpoint.Plan.PathPrefix = *editOpts.PathPrefix
		}
	}

	if editOpts.RequireAuth != nil {
		endpoint.Plan.RequireAuth = editOpts.RequireAuth
		if *editOpts.RequireAuth {
			endpoint.Plan.PublicRateLimitPerMin = 0
		}
	}

	if editOpts.PublicRateLimitPerMin != nil {
		willBePublic := !endpoint.RequiresAuth()
		if err := validation.RateLimitPerMin(*editOpts.PublicRateLimitPerMin); err != nil {
			return nil, err
		}
		if !willBePublic {
			return nil, fmt.Errorf(
				"--%s requires an anonymous endpoint (set --%s=false or choose an endpoint that already allows anonymous access)",
				flags.EndpointPublicRateLimit,
				flags.EndpointRequireAuth,
			)
		}
		endpoint.Plan.PublicRateLimitPerMin = *editOpts.PublicRateLimitPerMin
	}

	if editOpts.ServiceSet {
		project, err := loadMergedProjectForEdit()
		if err != nil {
			return nil, err
		}
		if err := reassignEndpointService(&endpoint, project, editOpts.Service); err != nil {
			return nil, err
		}
	}

	return &endpoint, nil
}

func loadMergedProjectForEdit() (types.Project, error) {
	repo := repository.New()
	statePrj, planPrj, err := repo.ReadBothProjects()
	if err != nil {
		return types.Project{}, err
	}
	return repository.MergeProjects(planPrj, statePrj)
}

func endpointDeployed(endpoint types.Endpoint) bool {
	return endpoint.State.Status != ""
}

// ValidateCanUpdate checks if the endpoint can be updated in the project.
func (u *updater) ValidateCanUpdate(project types.Project, endpoint *types.Endpoint, excludeID string) error {

	if endpoint.Plan.Name != "" {
		for _, existing := range project.Endpoints {
			if existing.ID != excludeID && existing.Plan.Name == endpoint.Plan.Name {
				return fmt.Errorf("an endpoint named %q already exists", endpoint.Plan.Name)
			}
		}
	}

	return validateUniqueRoute(project, endpoint.Plan.Hostname, endpoint.Plan.PathPrefix, excludeID)
}
