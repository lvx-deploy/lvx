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
	"context"
	"lvx-deploy/internal/types"
	"strings"
	"testing"
)

func TestServiceStepBindingCoverage(t *testing.T) {
	d := &Deployer{}
	audit := &ServiceAuditResult{StepReadiness: buildServiceStepReadiness(ObservedServiceState{})}
	for _, steps := range [][]deployStep{d.deploySteps(nil), d.deleteSteps(nil)} {
		if err := validateServiceSteps(steps, audit); err != nil {
			t.Fatal(err)
		}
	}
}

func TestServiceStepMissingBindingFailsExplicitly(t *testing.T) {
	key := types.StepAWSServiceIAMCreate
	steps := []deployStep{{key: key}}
	audit := &ServiceAuditResult{StepReadiness: map[string]bool{key: false}}
	if err := validateServiceSteps(steps, audit); err == nil || !strings.Contains(err.Error(), "execute binding") {
		t.Fatalf("got %v", err)
	}
	steps[0].fn = func(context.Context) error { return nil }
	delete(audit.StepReadiness, key)
	if err := validateServiceSteps(steps, audit); err == nil || !strings.Contains(err.Error(), "readiness binding") {
		t.Fatalf("got %v", err)
	}
	if err := validateServiceSteps(steps, nil); err == nil {
		t.Fatal("nil audit accepted")
	}
}
