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
	"fmt"
	"lvx-deploy/internal/command"
	"lvx-deploy/internal/defaults"
	"lvx-deploy/internal/domain/components/key"
	"lvx-deploy/internal/flags"
	"lvx-deploy/internal/id"
	"lvx-deploy/internal/types"
	"lvx-deploy/internal/types/common"
	"lvx-deploy/internal/validation"
	"time"
)

// AddCompanions plans an API key when endpoint add is invoked with --with-key.
func (h *Handler) AddCompanions(project *types.Project, endpoint types.Endpoint, addOpts *EndpointAddOptions) ([]command.AddCompanion, error) {
	if addOpts == nil || !addOpts.WithKey.Enabled() {
		return nil, nil
	}

	service, ok := serviceByID(project.Services, endpoint.Plan.ServiceID)
	if !ok {
		return nil, fmt.Errorf("service %q not found in project", endpoint.Plan.ServiceID)
	}

	companion := buildCompanionKey(endpoint, service, addOpts)
	if companion.Plan.Name != "" {
		prepared, err := validation.PrepareKeyName(companion.Plan.Name)
		if err != nil {
			return nil, fmt.Errorf("derived %w (use --%s or --%s=<name>)", err, flags.EndpointWithKey, flags.EndpointWithKey)
		}
		companion.Plan.Name = prepared
	}

	return []command.AddCompanion{{
		Key: companion,
	}}, nil
}

func serviceByID(services []types.Service, serviceID string) (types.Service, bool) {
	for _, s := range services {
		if s.ID == serviceID {
			return s, true
		}
	}
	return types.Service{}, false
}

func buildCompanionKey(endpoint types.Endpoint, service types.Service, addOpts *EndpointAddOptions) types.Key {
	rateLimit := defaults.DefaultRateLimitPerMin
	if addOpts.WithKeyRateLimitPerMin != nil {
		rateLimit = *addOpts.WithKeyRateLimitPerMin
	}

	return types.Key{
		ID: id.NewKeyID(),
		Plan: types.KeyConfig{
			Name:            deriveCompanionKeyName(endpoint, service, addOpts.WithKey.ExplicitName()),
			EndpointID:      endpoint.ID,
			RateLimitPerMin: rateLimit,
		},
		Meta: common.ComponentMeta{
			CreatedAt: time.Now().UTC(),
		},
	}
}

func deriveCompanionKeyName(endpoint types.Endpoint, service types.Service, keyNameFlag string) string {
	if keyNameFlag != "" {
		return keyNameFlag
	}
	if endpoint.Plan.Name != "" {
		return validation.CompanionKeyName(endpoint.Plan.Name)
	}
	if service.Plan.Name != "" {
		return validation.CompanionKeyName(service.Plan.Name)
	}
	return ""
}

// ValidateAddCompanion checks companion components planned by AddCompanions.
func (h *Handler) ValidateAddCompanion(project types.Project, companion command.AddCompanion) error {
	return (&key.Handler{}).Adder().Validate(project, companion.Key)
}
