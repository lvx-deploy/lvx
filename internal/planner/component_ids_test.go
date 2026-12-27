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

package planner

import "testing"

func TestIsSyntheticComponentID(t *testing.T) {
	synthetic := []string{
		NetworkFoundationComponentID,
		NetworkFoundationRepairComponentID,
		NetworkEdgeComponentID,
		ProjectStorageComponentID,
		DockerHubCredentialsComponentID,
		HuggingFaceCredentialsComponentID,
		ModelStagingWorkerComponentID,
		LvxAuthBinariesComponentID,
		ProjectComponentID,
	}
	for _, id := range synthetic {
		if !IsSyntheticComponentID(id) {
			t.Fatalf("expected synthetic id %q", id)
		}
	}
	if IsSyntheticComponentID("srv-test1234") {
		t.Fatal("expected user-assigned service id to be non-synthetic")
	}
}
