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
	"lvx-deploy/internal/command"
	"lvx-deploy/internal/id"
	"lvx-deploy/internal/repository"
	"lvx-deploy/internal/types"
	"lvx-deploy/internal/types/common"
	"time"
)

type adder struct{}

func (c *adder) AddNew(_ context.Context, addOpts *EndpointAddOptions, _ *types.Project) (types.Endpoint, error) {

	repo := repository.New()
	statePrj, planPrj, err := repo.ReadBothProjects()
	if err != nil {
		return types.Endpoint{}, err
	}
	projectPlan, err := repository.MergeProjects(planPrj, statePrj)
	if err != nil {
		return types.Endpoint{}, err
	}

	srv, err := command.ResolveComponentRef(
		projectPlan.Services,
		addOpts.Service,
		func(s types.Service) string { return s.ID },
		func(s types.Service) string { return s.Plan.Name },
		"service",
	)
	if err != nil {
		return types.Endpoint{}, err
	}
	if srv == nil {
		return types.Endpoint{}, fmt.Errorf("service with ID, name, or prefix %q not found in project", addOpts.Service)
	}

	planCfg := types.EndpointConfig{
		Name:        addOpts.Name,
		Desc:        addOpts.Desc,
		ServiceID:   srv.ID,
		Hostname:    addOpts.Hostname,
		PathPrefix:  addOpts.PathPrefix,
		RequireAuth: new(addOpts.RequireAuth),
	}
	if addOpts.PublicRateLimitPerMin != nil {
		planCfg.PublicRateLimitPerMin = *addOpts.PublicRateLimitPerMin
	}

	newEndpoint := types.Endpoint{
		ID:   id.NewEndpointID(),
		Plan: planCfg,
		Meta: common.ComponentMeta{
			CreatedAt: time.Now().UTC(),
		},
	}

	return newEndpoint, nil
}

// ValidateCanAdd checks if the endpoint can be added to the project.
func (c *adder) ValidateCanAdd(project types.Project, endpoint types.Endpoint) error {

	if endpoint.Plan.Name != "" {
		for _, existing := range project.Endpoints {
			if existing.Plan.Name == endpoint.Plan.Name {
				return fmt.Errorf("an endpoint named %q already exists", endpoint.Plan.Name)
			}
		}
	}

	return validateUniqueRoute(project, endpoint.Plan.Hostname, endpoint.Plan.PathPrefix, "")
}
