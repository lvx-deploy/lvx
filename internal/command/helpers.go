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
	"lvx-deploy/internal/types/common"
)

// FindComponentByID searches a slice of components by ID using a provided extractor function.
func FindComponentByID[T any](components []T, id string, extractor func(T) string) (*T, error) {
	for i, component := range components {
		if extractor(component) == id {
			return &components[i], nil
		}
	}
	return nil, nil
}

// FindComponentByName searches a slice of components by name using a provided extractor function.
func FindComponentByName[T any](components []T, name string, extractor func(T) string) (*T, error) {
	for i, component := range components {
		if extractor(component) == name {
			return &components[i], nil
		}
	}
	return nil, nil
}

// getComponentID extracts the ID from a component using the handler.
func (cs *CommandSet[T, A, E]) componentIdentity(component *T) (string, string, error) {
	adapter := cs.handler.PlanAdapter()
	return adapter.ID(*component), adapter.Name(*component), nil
}

func (cs *CommandSet[T, A, E]) componentIntent(component *T) (common.Action, error) {
	return cs.handler.PlanAdapter().Action(*component), nil
}
