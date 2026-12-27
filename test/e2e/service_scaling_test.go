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
	"strings"
	"testing"

	idUtil "lvx-deploy/internal/id"
)

func TestServiceScaling_AddElasticPlanFields(t *testing.T) {
	h := NewTestHelper(t)
	h.Run("project", "init", "--name", "scale-test", "--region", "us-west-2").AssertSuccess(t)

	imageID := idUtil.NewImageID()
	h.injectImageIntoPlan(t, imageID, "bundle", "")

	result := h.Run("service", "add", "bundle",
		"--name", "api",
		"-i", "1",
		"-I", "5",
		"--concurrency-target", "1.8",
	)
	result.AssertSuccess(t)
	result.AssertContains(t, "instance_type: g5.xlarge")

	plan := h.ReadPlanFile()
	for _, want := range []string{
		"min_instances: 1",
		"max_instances: 5",
		"concurrency_target: 1.8",
	} {
		if !strings.Contains(plan, want) {
			t.Fatalf("plan missing %q:\n%s", want, plan)
		}
	}
	h.Run("service", "edit", "api", "-i", "2", "-I", "4").AssertSuccess(t)
	plan = h.ReadPlanFile()
	for _, want := range []string{"min_instances: 2", "max_instances: 4"} {
		if !strings.Contains(plan, want) {
			t.Fatalf("edited plan missing %q:\n%s", want, plan)
		}
	}
}

func TestServiceScaling_ElasticDefaultsTarget(t *testing.T) {
	h := NewTestHelper(t)
	h.Run("project", "init", "--name", "scale-test", "--region", "us-west-2").AssertSuccess(t)
	imageID := idUtil.NewImageID()
	h.injectImageIntoPlan(t, imageID, "bundle", "")
	result := h.Run("service", "add", "bundle", "--name", "api", "--min-instances", "1", "--max-instances", "5").AssertSuccess(t)
	result.AssertContains(t, "Load-test your scaling target")
	result.AssertContains(t, "The default of 1.0 is a starting point")
	result.AssertContains(t, "Tune --concurrency-target")
	result.AssertContains(t, "/docs/03-guides/service-autoscaling/#choose-and-validate-a-target")
	if plan := h.ReadPlanFile(); !strings.Contains(plan, "concurrency_target: 1") {
		t.Fatalf("default target missing from plan:\n%s", plan)
	}
}

func TestServiceScaling_ExplicitZeroTargetIsRejected(t *testing.T) {
	h := NewTestHelper(t)
	h.Run("project", "init", "--name", "scale-test", "--region", "us-west-2").AssertSuccess(t)
	imageID := idUtil.NewImageID()
	h.injectImageIntoPlan(t, imageID, "bundle", "")
	result := h.Run("service", "add", "bundle", "--name", "api", "--min-instances", "1", "--max-instances", "3", "--concurrency-target", "0").AssertFailed(t)
	result.AssertContains(t, "greater than zero")
}

func TestServiceScaling_EditFixedToElasticRetainsTarget(t *testing.T) {
	h, serviceID, _ := setupActiveElasticService(t)
	h.Run("service", "edit", serviceID, "--min-instances", "1", "--max-instances", "1").AssertSuccess(t)
	// The existing explicit target is retained when returning to fixed capacity.
	h.Run("service", "edit", serviceID, "--max-instances", "3").AssertSuccess(t)
	if plan := h.ReadPlanFile(); !strings.Contains(plan, "concurrency_target: 1.8") {
		t.Fatalf("existing target was not retained:\n%s", plan)
	}
}

func TestServiceScaling_EditFixedToElasticUsesDefault(t *testing.T) {
	h := NewTestHelper(t)
	h.Run("project", "init", "--name", "scale-test", "--region", "us-west-2").AssertSuccess(t)
	imageID := idUtil.NewImageID()
	h.injectImageIntoPlan(t, imageID, "bundle", "")
	add := h.Run("service", "add", "bundle", "--name", "api").AssertSuccess(t)
	serviceID := h.ExtractIDFromOutput(add.Output)
	h.writeActiveServiceScaling(t, h.ExtractProjectIDFromPlan(), serviceID, imageID, 1, 1, 0)
	result := h.Run("service", "edit", serviceID, "--max-instances", "3").AssertSuccess(t)
	result.AssertContains(t, "Load-test your scaling target")
	if plan := h.ReadPlanFile(); !strings.Contains(plan, "concurrency_target: 1") {
		t.Fatalf("default target missing from plan:\n%s", plan)
	}
}

func TestServiceScaling_EditTargetPlansUpdateWithoutBootstrapStep(t *testing.T) {
	h, serviceID, _ := setupActiveElasticService(t)

	result := h.Run("service", "edit", serviceID, "--concurrency-target", "1.2")
	result.AssertSuccess(t)
	result.AssertContains(t, "Load-test your scaling target with representative traffic")
	result.AssertContains(t, "/docs/03-guides/service-autoscaling/#choose-and-validate-a-target")

	plan := h.ReadPlanFile()
	if !strings.Contains(plan, "on_deploy: UPDATE") {
		t.Fatalf("expected on_deploy UPDATE after target edit:\n%s", plan)
	}
	if !strings.Contains(plan, "concurrency_target: 1.2") {
		t.Fatalf("expected updated concurrency target in plan:\n%s", plan)
	}

	planOut := h.Run("plan", "--verbose").AssertSuccess(t)
	planOut.AssertContains(t, "Reconcile autoscaling policy")
	planOut.AssertNotContains(t, "Create temporary listener rule")
	planOut.AssertContains(t, "Update service")
	h.Run("service", "edit", serviceID, "--p95", "1500").AssertFailed(t)
}

func TestServiceScaling_EditMinInstancesPlansUpdate(t *testing.T) {
	h, serviceID, _ := setupActiveElasticService(t)

	result := h.Run("service", "edit", serviceID, "--min-instances", "2")
	result.AssertSuccess(t)

	plan := h.ReadPlanFile()
	if !strings.Contains(plan, "min_instances: 2") {
		t.Fatalf("expected min_instances 2:\n%s", plan)
	}
	if !strings.Contains(plan, "on_deploy: UPDATE") {
		t.Fatalf("expected on_deploy UPDATE:\n%s", plan)
	}

	planOut := h.Run("plan", "--verbose").AssertSuccess(t)
	planOut.AssertContains(t, "Update auto-scaling group capacity")
	planOut.AssertContains(t, "Verify EC2 capacity")
}

func setupActiveElasticService(t *testing.T) (*TestHelper, string, string) {
	t.Helper()
	h := NewTestHelper(t)
	h.Run("project", "init", "--name", "scale-test", "--region", "us-west-2").AssertSuccess(t)

	imageID := idUtil.NewImageID()
	h.injectImageIntoPlan(t, imageID, "bundle", "")

	add := h.Run("service", "add", "bundle",
		"--name", "api",
		"--min-instances", "1",
		"--max-instances", "5",
		"--concurrency-target", "1.8",
	).AssertSuccess(t)

	serviceID := h.ExtractIDFromOutput(add.Output)
	if serviceID == "" {
		t.Fatal("missing service id from add output")
	}

	projectID := h.ExtractProjectIDFromPlan()
	h.writeActiveServiceScaling(t, projectID, serviceID, imageID, 1, 5, 1.8)
	return h, serviceID, imageID
}
