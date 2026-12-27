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

package e2e

import (
	"os"
	"strings"
	"testing"
)

// Live AWS validation for endpoint service cutover (ALB listener rule retarget).
//
// Prerequisites: bootstrapped project with an ACTIVE HTTP endpoint and a second ACTIVE
// service (target group in state).
//
//	LVX_E2E_AWS=1 \
//	  LVX_E2E_AWS_PROJECT_DIR=/path/to/project \
//	  LVX_E2E_AWS_EXPECT_PROJECT_ID=prj-xxxxxxxx \
//	  LVX_E2E_AWS_ENDPOINT_ID=ept-xxxxxxxx \
//	  LVX_E2E_AWS_SERVICE_ID=srv-xxxxxxxx \
//	  LVX_E2E_AWS_RUN_ENDPOINT_RETARGET=1 \
//	  AWS_PROFILE=your-profile \
//	  go test ./test/e2e/ -run TestAWSEndpointServiceRetarget -count=1 -v -timeout 45m
func TestAWSEndpointServiceRetarget(t *testing.T) {
	skipUnlessLiveAWS(t)
	requireLiveAWSScenario(t, EnvE2EAWSRunEndpointRetarget)

	endpointRef := strings.TrimSpace(os.Getenv(EnvE2EAWSEndpointID))
	if endpointRef == "" {
		t.Skip("set " + EnvE2EAWSEndpointID + " to an ACTIVE endpoint ID or name")
	}
	serviceRef := strings.TrimSpace(os.Getenv(EnvE2EAWSServiceID))
	if serviceRef == "" {
		t.Skip("set " + EnvE2EAWSServiceID + " to the target ACTIVE service ID")
	}
	h := NewAWSTestHelper(t)

	edit := h.RunLive("endpoint", "edit", endpointRef, "--service", serviceRef)
	if edit.ExitCode != 0 {
		t.Fatalf("endpoint edit exit %d:\n%s", edit.ExitCode, edit.Output)
	}
	if !strings.Contains(edit.Output, "service_id:") {
		t.Fatalf("expected service_id change in edit diff:\n%s", edit.Output)
	}

	deploy := h.RunLive("deploy", "--yes", "--no-wait-services")
	if deploy.ExitCode != 0 {
		t.Fatalf("deploy exit %d:\n%s", deploy.ExitCode, deploy.Output)
	}
	if !strings.Contains(deploy.Output, "Retarget") &&
		!strings.Contains(deploy.Output, "listener rule") &&
		!strings.Contains(deploy.Output, "Deployment complete") {
		t.Fatalf("expected retarget or deploy success in output:\n%s", deploy.Output)
	}
}
