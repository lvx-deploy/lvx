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

package service

import (
	"testing"

	deploymeta "lvx-deploy/internal/deploy/deployment"
	"lvx-deploy/internal/types"
)

func TestStepsForMode_BootstrapRoutingOnly(t *testing.T) {
	d := &Deployer{}
	steps := d.stepsForMode(nil, deploymeta.ServiceDeployModeBootstrapRoutingOnly)
	if len(steps) != 1 {
		t.Fatalf("expected 1 step, got %d: %#v", len(steps), steps)
	}
	if steps[0].key != types.StepAWSServiceBootstrapListenerRuleCreate {
		t.Fatalf("got %q", steps[0].key)
	}
}

func TestStepsForMode_ProvisionOnlyStopsBeforeBootstrapRule(t *testing.T) {
	d := &Deployer{}
	provision := d.stepsForMode(nil, deploymeta.ServiceDeployModeProvisionOnly)
	if len(provision) == 0 {
		t.Fatal("expected provision steps")
	}
	if provision[len(provision)-1].key != types.StepAWSServiceCreateASGScalingPolicy {
		t.Fatalf("expected last provision step to be ASG scaling policy, got %q", provision[len(provision)-1].key)
	}
	for _, step := range provision {
		if step.key == types.StepAWSServiceBootstrapListenerRuleCreate ||
			step.key == types.StepAWSServiceWaitInstance ||
			step.key == types.StepAWSServiceWaitReady {
			t.Fatalf("provision mode must not include %q", step.key)
		}
	}
}

func TestStepsForMode_BootstrapOnlyRunsWaitSteps(t *testing.T) {
	d := &Deployer{}
	bootstrap := d.stepsForMode(nil, deploymeta.ServiceDeployModeBootstrapOnly)
	if len(bootstrap) != 2 {
		t.Fatalf("expected 2 bootstrap steps, got %d: %#v", len(bootstrap), bootstrap)
	}
	if bootstrap[0].key != types.StepAWSServiceWaitInstance {
		t.Fatalf("expected wait_instance first, got %q", bootstrap[0].key)
	}
	if bootstrap[1].key != types.StepAWSServiceWaitReady {
		t.Fatalf("expected wait_ready second, got %q", bootstrap[1].key)
	}
}

func TestStepsForMode_FullIncludesAllSteps(t *testing.T) {
	d := &Deployer{}
	all := d.deploySteps(nil)
	full := d.stepsForMode(nil, deploymeta.ServiceDeployModeFull)
	if len(full) != len(all) {
		t.Fatalf("full mode step count mismatch: got %d want %d", len(full), len(all))
	}
}
