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

package command

import (
	"lvx-deploy/internal/types"
	"lvx-deploy/internal/types/state"
)

// modelExistsInState returns true if a model with the given ID has been staged/deployed.
func modelExistsInState(stateModels []state.Model, id string) bool {
	for _, sm := range stateModels {
		if sm.ID == id {
			return true
		}
	}
	return false
}

func imageExistsInState(stateImages []state.Image, id string) bool {
	for _, img := range stateImages {
		if img.ID == id {
			return true
		}
	}
	return false
}

func serviceExistsInState(services []types.Service, id string) bool {
	for _, s := range services {
		if s.ID == id && s.State.Status != "" {
			return true
		}
	}
	return false
}

func endpointExistsInState(endpoints []types.Endpoint, id string) bool {
	for _, e := range endpoints {
		if e.ID == id && e.State.Status != "" {
			return true
		}
	}
	return false
}

func keyExistsInState(keys []types.Key, id string) bool {
	for _, k := range keys {
		if k.ID == id && k.State.Status != "" {
			return true
		}
	}
	return false
}
