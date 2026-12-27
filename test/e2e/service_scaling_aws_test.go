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

// Live AWS validation for service autoscaling against a dedicated bootstrapped project.
//
// Quick smoke (preflight only):
//
//	LVX_E2E_AWS=1 LVX_E2E_AWS_PROJECT_DIR=/path/to/project LVX_E2E_AWS_EXPECT_PROJECT_ID=prj-xxxxxxxx go test ./test/e2e/ -run 'TestAWSSmoke_Preflight' -count=1 -v
//
// Full scaling smoke (mutates plan + deploys; use --no-wait-services):
//
//	LVX_E2E_AWS=1 \
//	  LVX_E2E_AWS_PROJECT_DIR=/path/to/project \
//	  LVX_E2E_AWS_EXPECT_PROJECT_ID=prj-xxxxxxxx \
//	  LVX_E2E_AWS_SERVICE_ID=srv-xxxxxxxx \
//	  LVX_E2E_AWS_RUN_SCALING=1 \
//	  AWS_PROFILE=your-profile \
//	  go test ./test/e2e/ -run TestServiceScalingAWS -count=1 -v -timeout 45m
func TestServiceScalingAWS(t *testing.T) {
	skipUnlessLiveAWS(t)
	requireLiveAWSScenario(t, EnvE2EAWSRunScaling)

	serviceID := strings.TrimSpace(os.Getenv(EnvE2EAWSServiceID))
	if serviceID == "" {
		t.Skip("set " + EnvE2EAWSServiceID + " to an ACTIVE service with elastic scaling configured")
	}
	h := NewAWSTestHelper(t)

	t.Run("EditTargetDeploy", func(t *testing.T) {
		edit := h.RunLive("service", "edit", serviceID, "--concurrency-target", "1.2")
		if edit.ExitCode != 0 {
			t.Fatalf("service edit exit %d:\n%s", edit.ExitCode, edit.Output)
		}
		if !strings.Contains(edit.Output, "concurrency_target: 1.2") && !strings.Contains(edit.Output, "1.2") {
			t.Fatalf("expected concurrency target edit in output:\n%s", edit.Output)
		}

		deploy := h.RunLive("deploy", "--yes", "--no-wait-services")
		if deploy.ExitCode != 0 {
			t.Fatalf("deploy exit %d:\n%s", deploy.ExitCode, deploy.Output)
		}
		deploy.AssertNotContains(t, "Deployment already in progress")
	})

	t.Run("EditMinInstancesDeploy", func(t *testing.T) {
		edit := h.RunLive("service", "edit", serviceID, "--min-instances", "2")
		if edit.ExitCode != 0 {
			t.Fatalf("service edit exit %d:\n%s", edit.ExitCode, edit.Output)
		}

		deploy := h.RunLive("deploy", "--yes", "--no-wait-services")
		if deploy.ExitCode != 0 {
			t.Fatalf("deploy exit %d:\n%s", deploy.ExitCode, deploy.Output)
		}
	})
}
