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

import "lvx-deploy/internal/types/common"

// Component holds identity fields shared by slice components in lvx-state.yaml.
type Component struct {
	Name string               `json:"name,omitempty" yaml:"name,omitempty"`
	ID   string               `json:"id" yaml:"id"`
	Meta common.ComponentMeta `json:"meta,omitempty" yaml:"meta,omitempty"`
}

// ComponentID returns a Component with only ID set for use in struct literals.
func ComponentID(id string) Component {
	return Component{ID: id}
}

// ComponentIDName returns a Component with ID and Name set for use in struct literals.
func ComponentIDName(id, name string) Component {
	return Component{ID: id, Name: name}
}
