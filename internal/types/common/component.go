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

package common

import (
	"strings"
	"time"
)

type ComponentMeta struct {
	CreatedAt time.Time  `json:"created_at" yaml:"created_at"`
	UpdatedAt *time.Time `json:"updated_at,omitempty" yaml:"updated_at,omitempty"`
}

type ComponentKind string

const (
	ComponentKindModel          ComponentKind = "model"
	ComponentKindNetwork        ComponentKind = "network"
	ComponentKindImage          ComponentKind = "image"
	ComponentKindService        ComponentKind = "service"
	ComponentKindEndpoint       ComponentKind = "endpoint"
	ComponentKindKey            ComponentKind = "key"
	ComponentKindStagingWorker  ComponentKind = "staging_worker"
	ComponentKindProject        ComponentKind = "project"
	ComponentKindProjectStorage ComponentKind = "project_storage"
	ComponentKindCredentials    ComponentKind = "credentials"
	ComponentKindAuthBinaries   ComponentKind = "auth_binaries"
	ComponentKindAuthManifest   ComponentKind = "auth_manifest"
)

// Display returns the capitalized display label for a ComponentKind.
// Underscores in the kind value are converted to spaces.
func (k ComponentKind) Display() string {
	if len(k) == 0 {
		return ""
	}
	s := strings.ReplaceAll(string(k), "_", " ")
	return strings.ToUpper(string(s[:1])) + s[1:]
}
