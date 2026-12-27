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
	"context"
	"os"
	"strings"
	"testing"
	"time"
)

// TestLiveAWSScenarioPreflight is the non-mutating release-row gate. Run it
// after the scenario plan is complete and before any deploy that can launch
// workers, services, or other billable resources.
func TestLiveAWSScenarioPreflight(t *testing.T) {
	skipUnlessLiveAWS(t)
	requireLiveAWSScenario(t, EnvE2EAWSRunPreflight)

	sourceRoot, err := livePreflightSourceRoot()
	if err != nil {
		t.Fatal("live AWS preflight could not resolve the source checkout")
	}
	config, err := loadLiveScenarioPreflightConfig(sourceRoot, os.Getenv)
	if err != nil {
		t.Fatal(err)
	}
	helper := NewAWSTestHelper(t)
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	checks, err := runLiveScenarioPreflight(ctx, config, liveScenarioPreflightDeps{
		Process:      execLiveProcessRunner{},
		RunCandidate: liveCandidatePreflightRunner(helper),
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, check := range checks {
		t.Logf("PASS: %s - %s", check.Name, check.Detail)
	}
}

func TestAWSSmoke_Preflight(t *testing.T) {
	skipUnlessLiveAWS(t)
	h := NewAWSTestHelper(t)

	out := h.RunLive("preflight")
	if out.ExitCode != 0 {
		t.Fatalf("preflight exit %d:\n%s", out.ExitCode, out.Output)
	}
	if !strings.Contains(out.Output, "Result: READY") {
		t.Fatalf("expected READY preflight, got:\n%s", out.Output)
	}
}

func TestAWSSmoke_Plan(t *testing.T) {
	skipUnlessLiveAWS(t)
	requireLiveAWSScenario(t, EnvE2EAWSRunDeployPlan)
	h := NewAWSTestHelper(t)

	out := h.RunLive("plan")
	if out.ExitCode != 0 {
		t.Fatalf("plan exit %d:\n%s", out.ExitCode, out.Output)
	}
	if !strings.Contains(out.Output, "Order of Operations") && !strings.Contains(out.Output, "Result:") {
		t.Fatalf("unexpected plan output:\n%s", out.Output)
	}
}
