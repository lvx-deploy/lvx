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

package render

import (
	"strings"

	"lvx-deploy/internal/deploy/deployment"
	"testing"
)

func TestModelStagingWorkerLaunch_FailoverSuccess(t *testing.T) {
	r, buf := testRenderer(false)
	hooks := r.ModelStagingWorkerLaunchHooks()

	hooks.Start()
	hooks.Step(deployment.ModelStagingWorkerStepIAM)
	hooks.Done(deployment.ModelStagingWorkerStepIAM)
	hooks.Step(deployment.ModelStagingWorkerStepSG)
	hooks.Done(deployment.ModelStagingWorkerStepSG)
	hooks.Step(deployment.ModelStagingWorkerStepEC2)
	hooks.Done(deployment.ModelStagingWorkerStepEC2)
	hooks.Launched("subnet-used", "subnet-primary")

	out := buf.String()
	for _, want := range []string{
		"Launching Ephemeral Worker",
		"Ensuring staging worker IAM…",
		"Ensuring staging worker security group…",
		"Launching ephemeral EC2 instance…",
		"[✓] Model staging worker launched in subnet subnet-used (primary subnet-primary lacked instance capacity)",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q\n---\n%s", want, out)
		}
	}
	if strings.Count(out, "Launching Ephemeral Worker") != 1 {
		t.Fatalf("heading should print once:\n%s", out)
	}
}

func TestModelStagingWorkerLaunch_AvailabilityFailover(t *testing.T) {
	r, buf := testRenderer(false)
	hooks := r.ModelStagingWorkerLaunchHooks()
	hooks.LaunchFailover = deployment.WorkerLaunchFailoverAvailability
	hooks.Launched("subnet-used", "subnet-primary")

	out := buf.String()
	if !strings.Contains(out, "primary subnet-primary is in an availability zone that does not offer this instance type") {
		t.Fatalf("missing availability note:\n%s", out)
	}
	if strings.Contains(out, "lacked instance capacity") {
		t.Fatalf("availability failover should not mention capacity:\n%s", out)
	}
}

func TestModelStagingWorkerLaunch_SameSubnetOmitsFailover(t *testing.T) {
	r, buf := testRenderer(false)
	hooks := r.ModelStagingWorkerLaunchHooks()

	hooks.Start()
	hooks.Step(deployment.ModelStagingWorkerStepEC2)
	hooks.Done(deployment.ModelStagingWorkerStepEC2)
	hooks.Launched("subnet-a", "subnet-a")

	out := buf.String()
	if !strings.Contains(out, "[✓] Model staging worker launched in subnet subnet-a") {
		t.Fatalf("missing success line:\n%s", out)
	}
	if strings.Contains(out, "lacked instance capacity") {
		t.Fatalf("same-subnet launch should not mention failover:\n%s", out)
	}
}

func TestModelStagingWorkerLaunch_FailureSkipsSuccess(t *testing.T) {
	r, buf := testRenderer(false)
	hooks := r.ModelStagingWorkerLaunchHooks()

	hooks.Start()
	hooks.Step(deployment.ModelStagingWorkerStepIAM)
	hooks.Fail(deployment.ModelStagingWorkerStepIAM, "CreateRole failed")

	out := buf.String()
	if !strings.Contains(out, "Launching Ephemeral Worker") {
		t.Fatalf("missing heading:\n%s", out)
	}
	if !strings.Contains(out, "Ensuring staging worker IAM…") {
		t.Fatalf("missing running line:\n%s", out)
	}
	if !strings.Contains(out, "Ensuring staging worker IAM failed: CreateRole failed") {
		t.Fatalf("missing failed step:\n%s", out)
	}
	if strings.Contains(out, "Model staging worker launched") {
		t.Fatalf("failed launch must not print the success line:\n%s", out)
	}
}

func TestModelStagingWorkerLaunch_OmitsUnknownSubnet(t *testing.T) {
	r, buf := testRenderer(false)
	hooks := r.ModelStagingWorkerLaunchHooks()
	hooks.Start()
	hooks.Launched("", "")

	out := buf.String()
	if !strings.Contains(out, "[✓] Model staging worker launched") {
		t.Fatalf("missing success line:\n%s", out)
	}
	if strings.Contains(out, "in subnet") {
		t.Fatalf("unknown subnet should be omitted:\n%s", out)
	}
}

func TestModelStagingWorkerLaunchHooks_NilSafe(t *testing.T) {
	var hooks *deployment.ModelStagingWorkerLaunchHooks
	hooks.Start()
	hooks.Step(deployment.ModelStagingWorkerStepIAM)
	hooks.Done(deployment.ModelStagingWorkerStepIAM)
	hooks.Fail(deployment.ModelStagingWorkerStepIAM, "nope")
	hooks.Launched("subnet-a", "subnet-b")
}
