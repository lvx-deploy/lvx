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

package deploy

import (
	"testing"

	"gopkg.in/yaml.v3"
	"lvx-deploy/internal/types/state"
)

func TestCutoverPreviousServicesPersistAndCloneIndependently(t *testing.T) {
	original := state.Endpoint{AWS: &state.EndpointAWS{CutoverPreviousServices: []string{"old"}}}
	cloned := cloneEndpointState(original)
	cloned.AWS.CutoverPreviousServices[0] = "other"
	if original.AWS.CutoverPreviousServices[0] != "old" {
		t.Fatal("cloning endpoint state must not alias cutover history")
	}
	data, err := yaml.Marshal(original)
	if err != nil {
		t.Fatal(err)
	}
	var restored state.Endpoint
	if err := yaml.Unmarshal(data, &restored); err != nil {
		t.Fatal(err)
	}
	if restored.AWS == nil || len(restored.AWS.CutoverPreviousServices) != 1 || restored.AWS.CutoverPreviousServices[0] != "old" {
		t.Fatalf("cutover history did not survive state reload: %+v", restored.AWS)
	}
}
