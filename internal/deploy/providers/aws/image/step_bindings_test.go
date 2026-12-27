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

package image

import "testing"

func TestDeleteDescriptorBindings(t *testing.T) {
	d := &DeleteDeployer{}
	ready := d.auditDeleteReadiness(t.Context())
	for _, step := range d.deleteSteps() {
		if step.fn == nil || step.ready == nil {
			t.Fatalf("missing binding %s", step.key)
		}
		if _, ok := ready[step.key]; !ok {
			t.Fatalf("missing audit readiness %s", step.key)
		}
	}
}
