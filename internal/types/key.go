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

// Key is the merged runtime representation of an API key component.
type Key struct {
	OnDeploy common.Action

	ID string

	Plan  KeyConfig
	State state.Key

	Meta common.ComponentMeta
}

// DisplayName returns the friendly key name when set, otherwise the key ID.
func (k Key) DisplayName() string {
	if k.Plan.Name != "" {
		return k.Plan.Name
	}
	return k.ID
}

type KeyConfig struct {
	Name string
	Desc string

	EndpointID      string
	RateLimitPerMin int
}
