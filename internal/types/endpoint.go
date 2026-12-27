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

package types

import (
	"lvx-deploy/internal/types/common"
	"lvx-deploy/internal/types/state"
)

// Endpoint is the merged runtime representation of an API endpoint component.
type Endpoint struct {
	OnDeploy common.Action

	ID string

	Plan  EndpointConfig
	State state.Endpoint

	Meta common.ComponentMeta
}

// DisplayName returns the friendly endpoint name when set, otherwise the endpoint ID.
func (e Endpoint) DisplayName() string {
	if e.Plan.Name != "" {
		return e.Plan.Name
	}
	return e.ID
}

// RequiresAuth reports whether the endpoint requires API key authentication.
// Auth is required by default when the setting is omitted.
func (e Endpoint) RequiresAuth() bool {
	return e.Plan.RequireAuth == nil || *e.Plan.RequireAuth
}

type EndpointConfig struct {
	Name string
	Desc string

	ServiceID string

	Hostname   string
	PathPrefix string

	RequireAuth           *bool // Nil means authentication is required.
	PublicRateLimitPerMin int   // PublicRateLimitPerMin is the per-IP rate limit for this endpoint when authentication is disabled (0 = sidecar default).
}
