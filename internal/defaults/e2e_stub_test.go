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

package defaults

import "testing"

func TestE2EStubImageBuildFailureRequiresAWSStub(t *testing.T) {
	t.Setenv(E2EStubImageBuildFailureEnv, "1")
	t.Setenv(E2EStubAWSEnv, "")
	if E2EStubImageBuildFailureEnabled() {
		t.Fatal("failure stub must remain disabled without the AWS e2e stub")
	}

	t.Setenv(E2EStubAWSEnv, "1")
	if !E2EStubImageBuildFailureEnabled() {
		t.Fatal("failure stub should be enabled when both e2e flags are set")
	}
}
