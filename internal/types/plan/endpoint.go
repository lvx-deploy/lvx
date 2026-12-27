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

package plan

import (
	"fmt"

	"gopkg.in/yaml.v3"
)

type Endpoint struct {
	Component  `yaml:",inline" json:",inline"`
	ServiceID  string `json:"service_id" yaml:"service_id"`
	Hostname   string `json:"hostname" yaml:"hostname"`
	PathPrefix string `json:"path_prefix" yaml:"path_prefix"`
	// RequireAuth defaults to true when omitted.
	RequireAuth *bool `json:"require_auth,omitempty" yaml:"require_auth,omitempty"`
	// PublicRateLimitPerMin caps anonymous per-IP throughput on this endpoint (lvx-auth).
	// Zero omits the field and uses the sidecar default (see docs/03-guides/abuse-protection.md).
	PublicRateLimitPerMin int `json:"public_rate_limit_per_min,omitempty" yaml:"public_rate_limit_per_min,omitempty"`
}

// RequiresAuth returns the secure default when the setting is omitted.
func (e Endpoint) RequiresAuth() bool { return e.RequireAuth == nil || *e.RequireAuth }

// UnmarshalYAML validates the authentication setting before applying defaults.
func (e *Endpoint) UnmarshalYAML(node *yaml.Node) error {
	type endpointAlias Endpoint
	var decoded endpointAlias
	if err := node.Decode(&decoded); err != nil {
		return err
	}
	var current *yaml.Node
	for i := 0; i+1 < len(node.Content); i += 2 {
		switch node.Content[i].Value {
		case "public":
			return fmt.Errorf("unknown endpoint field public; use require_auth")
		case "require_auth":
			current = node.Content[i+1]
		}
	}
	if current != nil && (current.Tag != "!!bool") {
		return fmt.Errorf("endpoint require_auth must be a boolean")
	}
	*e = Endpoint(decoded)
	return nil
}
