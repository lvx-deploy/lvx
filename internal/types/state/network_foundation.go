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

package state

import "time"

// ResourceNodeStatus tracks per-resource lifecycle in the foundation skeleton.
type ResourceNodeStatus string

const (
	ResourceNodeStatusPending  ResourceNodeStatus = "pending"
	ResourceNodeStatusReady    ResourceNodeStatus = "ready"
	ResourceNodeStatusDegraded ResourceNodeStatus = "degraded"
	ResourceNodeStatusError    ResourceNodeStatus = "error"
)

// PublicRoutingReadiness tracks whether public subnets have IGW routing for staging.
type PublicRoutingReadiness string

const (
	PublicRoutingPending  PublicRoutingReadiness = "pending"
	PublicRoutingReady    PublicRoutingReadiness = "ready"
	PublicRoutingDegraded PublicRoutingReadiness = "degraded"
)

// NetworkFoundationReadiness is the aggregate readiness snapshot for foundation.
type NetworkFoundationReadiness struct {
	PublicRouting PublicRoutingReadiness `json:"public_routing,omitempty" yaml:"public_routing,omitempty"`
	UpdatedAt     time.Time              `json:"updated_at,omitempty" yaml:"updated_at,omitempty"`
}
