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

import "os"

// HFRevisionAPIBaseEnv overrides the HuggingFace revision API host for offline tests
// (test/e2e sets this to an httptest server URL). Not for production use.
const HFRevisionAPIBaseEnv = "LVX_HF_REVISION_API_BASE"

// E2EStubRegistryEnv stubs container registry digest/tag lookups for offline e2e.
const E2EStubRegistryEnv = "LVX_E2E_STUB_REGISTRY"

// E2EStubRegistryEnabled reports whether registry resolution should return fixed test data.
func E2EStubRegistryEnabled() bool {
	return os.Getenv(E2EStubRegistryEnv) == "1"
}
