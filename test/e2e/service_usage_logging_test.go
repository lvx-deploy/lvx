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
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"lvx-deploy/internal/defaults"
	idUtil "lvx-deploy/internal/id"
)

func addServiceForLogging(t *testing.T, extraArgs ...string) (*TestHelper, string) {
	t.Helper()
	h := NewTestHelper(t)
	h.Run("project", "init", "--name", "usage-test", "--region", "us-west-2").AssertSuccess(t)
	h.injectImageIntoPlan(t, idUtil.NewImageID(), "bundle", "")

	args := append([]string{"service", "add", "bundle", "--name", "api"}, extraArgs...)
	add := h.Run(args...).AssertSuccess(t)
	serviceID := h.ExtractIDFromOutput(add.Output)
	if serviceID == "" {
		t.Fatal("missing service id from add output")
	}
	return h, serviceID
}

// recordReconciledLogging marks the active service as deployed with the given usage
// settings, as a completed deploy would.
func recordReconciledLogging(t *testing.T, h *TestHelper, enabled bool, retentionDays int) {
	t.Helper()
	statePath := filepath.Join(h.tempDir, defaults.StateFileName)
	raw, err := os.ReadFile(statePath)
	if err != nil {
		t.Fatalf("read state: %v", err)
	}
	marker := "      reconciled_scaling:\n"
	if !strings.Contains(string(raw), marker) {
		t.Fatalf("state has no reconciled_scaling block:\n%s", raw)
	}
	block := "      reconciled_logging:\n" +
		"        usage_enabled: " + strconv.FormatBool(enabled) + "\n" +
		"        usage_retention_days: " + strconv.Itoa(retentionDays) + "\n"
	out := strings.Replace(string(raw), marker, block+marker, 1)
	if err := os.WriteFile(statePath, []byte(out), 0o644); err != nil {
		t.Fatalf("write state: %v", err)
	}
}

func TestServiceUsageLogging_AddPersistsDefaults(t *testing.T) {
	h, _ := addServiceForLogging(t)

	plan := h.ReadPlanFile()
	for _, want := range []string{"logging:", "usage:", "enabled: true", "retention_days: 7"} {
		if !strings.Contains(plan, want) {
			t.Fatalf("plan missing %q:\n%s", want, plan)
		}
	}
}

func TestServiceUsageLogging_AddWithFlags(t *testing.T) {
	h, _ := addServiceForLogging(t, "--usage-logging=false", "--usage-log-retention", "30")

	plan := h.ReadPlanFile()
	for _, want := range []string{"enabled: false", "retention_days: 30"} {
		if !strings.Contains(plan, want) {
			t.Fatalf("plan missing %q:\n%s", want, plan)
		}
	}
}

func TestServiceUsageLogging_AddRejectsUnsupportedRetention(t *testing.T) {
	h := NewTestHelper(t)
	h.Run("project", "init", "--name", "usage-test", "--region", "us-west-2").AssertSuccess(t)
	h.injectImageIntoPlan(t, idUtil.NewImageID(), "bundle", "")

	before := h.ReadPlanFile()
	h.Run("service", "add", "bundle", "--name", "api", "--usage-log-retention", "8").
		AssertFailed(t).
		AssertContains(t, "retention")
	if after := h.ReadPlanFile(); after != before {
		t.Fatalf("plan must not change when validation fails:\n%s", after)
	}
}

func TestServiceUsageLogging_PlanShowsUsageLogGroupOnCreate(t *testing.T) {
	h, _ := addServiceForLogging(t)
	h.Run("plan", "--verbose").AssertSuccess(t).AssertContains(t, "Create usage log group")

	disabled, _ := addServiceForLogging(t, "--usage-logging=false")
	out := disabled.Run("plan", "--verbose").AssertSuccess(t)
	// Disabled services never create the group; the step is skipped at deploy time.
	out.AssertContains(t, "Create service")
}

func TestServiceUsageLogging_EditRetentionPlansUpdate(t *testing.T) {
	h, serviceID, _ := setupActiveElasticService(t)
	recordReconciledLogging(t, h, true, 7)

	h.Run("service", "edit", serviceID, "--usage-log-retention", "30").AssertSuccess(t)

	plan := h.ReadPlanFile()
	if !strings.Contains(plan, "on_deploy: UPDATE") {
		t.Fatalf("expected on_deploy UPDATE after retention edit:\n%s", plan)
	}
	if !strings.Contains(plan, "retention_days: 30") {
		t.Fatalf("expected updated retention in plan:\n%s", plan)
	}

	out := h.Run("plan", "--verbose").AssertSuccess(t)
	out.AssertContains(t, "Reconcile usage log group")
	out.AssertContains(t, "retention_days")
	out.AssertNotContains(t, "Create temporary listener rule")
}

func TestServiceUsageLogging_EditDisablePlansUpdate(t *testing.T) {
	h, serviceID, _ := setupActiveElasticService(t)
	recordReconciledLogging(t, h, true, 7)

	h.Run("service", "edit", serviceID, "--usage-logging=false").AssertSuccess(t)

	plan := h.ReadPlanFile()
	if !strings.Contains(plan, "on_deploy: UPDATE") || !strings.Contains(plan, "enabled: false") {
		t.Fatalf("expected UPDATE with usage logging disabled:\n%s", plan)
	}

	out := h.Run("plan", "--verbose").AssertSuccess(t)
	// Disabling creates nothing; the opt-out travels in the auth manifest, so the plan
	// shows the change as a diff rather than an infrastructure step.
	out.AssertContains(t, "enabled: true -> false")
	out.AssertNotContains(t, "Reconcile usage log group")
}

func TestServiceUsageLogging_EditRestatingDeployedValuesIsNotAnUpdate(t *testing.T) {
	h, serviceID, _ := setupActiveElasticService(t)
	recordReconciledLogging(t, h, true, 7)

	h.Run("service", "edit", serviceID, "--usage-logging=true", "--usage-log-retention", "7").AssertSuccess(t)

	if plan := h.ReadPlanFile(); strings.Contains(plan, "on_deploy: UPDATE") {
		t.Fatalf("restating the deployed values must not plan an update:\n%s", plan)
	}
}

func TestServiceUsageLogging_ServiceDeployedBeforeFeatureShowsPendingUpdate(t *testing.T) {
	// No reconciled_logging in state: the service predates usage logging, so the next
	// update turns it on (log group + manifest opt-in).
	h, serviceID, _ := setupActiveElasticService(t)

	h.Run("service", "edit", serviceID, "--concurrency-target", "1.2").AssertSuccess(t)

	h.Run("plan", "--verbose").AssertSuccess(t).AssertContains(t, "Reconcile usage log group")
}
