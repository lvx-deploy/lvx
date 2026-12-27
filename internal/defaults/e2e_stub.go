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

// E2EStubAWSEnv enables offline deploy-session e2e tests (test/e2e only).
const E2EStubAWSEnv = "LVX_E2E_STUB_AWS"

// E2EStubAWSEnabled reports whether deploy should skip live AWS credential and audit calls.
func E2EStubAWSEnabled() bool {
	return os.Getenv(E2EStubAWSEnv) == "1"
}

// E2EStubImageBuildFailureEnv makes the offline AWS provider report a terminal
// image-build failure. It is honored only when E2EStubAWSEnv is also enabled.
const E2EStubImageBuildFailureEnv = "LVX_E2E_STUB_IMAGE_BUILD_FAILURE"

// E2EStubImageBuildFailureEnabled reports whether the offline CLI contract test
// requested a terminal image-build failure.
func E2EStubImageBuildFailureEnabled() bool {
	return E2EStubAWSEnabled() && os.Getenv(E2EStubImageBuildFailureEnv) == "1"
}

// E2EStubEC2OfferingsEnv enables offline image and service instance-type resolution in e2e tests.
const E2EStubEC2OfferingsEnv = "LVX_E2E_STUB_EC2_OFFERINGS"

// E2EStubEC2OfferingsEnabled reports whether EC2 instance-type lookups should be stubbed.
func E2EStubEC2OfferingsEnabled() bool {
	return os.Getenv(E2EStubEC2OfferingsEnv) == "1"
}
