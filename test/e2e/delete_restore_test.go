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
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"lvx-deploy/internal/defaults"
)

type lifecycleGraph struct {
	projectID  string
	modelID    string
	imageID    string
	serviceID  string
	endpointID string
	keyID      string
}

func setupLifecycleGraph(t *testing.T, deployed bool) (*TestHelper, lifecycleGraph) {
	t.Helper()
	h := NewTestHelper(t)
	h.InitProject("lifecycle", "us-west-2").AssertSuccess(t)

	graph := lifecycleGraph{
		projectID: h.ExtractProjectIDFromPlan(),
		modelID:   "mdl-life0001",
		imageID:   "img-life0001",
	}
	h.injectModelIntoPlanYAML(t, graph.modelID, "weights", "org/model")
	h.injectImageIntoPlan(t, graph.imageID, "bundle", graph.modelID)

	service := h.Run("service", "add", "bundle", "--name", "api", "--yes").AssertSuccess(t)
	graph.serviceID = h.ExtractIDWithPrefix(service.Output, "srv")
	if graph.serviceID == "" {
		t.Fatal("service ID missing from add output")
	}
	endpoint := h.Run("endpoint", "add", graph.serviceID, "--name", "public", "--with-key=team", "--yes").AssertSuccess(t)
	graph.endpointID = h.ExtractIDWithPrefix(endpoint.Output, "ept")
	graph.keyID = h.ExtractIDWithPrefix(endpoint.Output, "key")
	if graph.endpointID == "" || graph.keyID == "" {
		t.Fatalf("endpoint/key IDs missing from add output:\n%s", endpoint.Output)
	}

	if deployed {
		writeLifecycleState(t, h, graph)
		clearCreateIntents(t, h)
	}
	return h, graph
}

func writeLifecycleState(t *testing.T, h *TestHelper, graph lifecycleGraph) {
	t.Helper()
	body := fmt.Sprintf(`id: %s
models:
  - id: %s
    name: weights
    status: READY
images:
  - id: %s
    name: bundle
    status: READY
    model_id: %s
    instance_type: g5.xlarge
    build:
      destination:
        ami_id: ami-0123456789abcdef0
        fingerprint: sha256:e2etest
        container_port: 8000
        listen_port: 8080
        container_health_path: /health
        launch_command: docker start lvx-srv
services:
  - id: %s
    name: api
    status: ACTIVE
endpoints:
  - id: %s
    name: public
    status: ACTIVE
    aws:
      url: http://example.test
      target_hostname: example.test
      listener_arn: arn:aws:elasticloadbalancing:us-west-2:111122223333:listener/app/test
      listener_rule_arn: arn:aws:elasticloadbalancing:us-west-2:111122223333:listener-rule/app/test
keys:
  - id: %s
    name: team
    status: ACTIVE
    aws:
      secret_arn: arn:aws:secretsmanager:us-west-2:111122223333:secret:test
meta:
  created_at: "2026-01-01T00:00:00Z"
`, graph.projectID, graph.modelID, graph.imageID, graph.modelID, graph.serviceID, graph.endpointID, graph.keyID)
	if err := os.WriteFile(filepath.Join(h.tempDir, defaults.StateFileName), []byte(body), 0644); err != nil {
		t.Fatalf("write lifecycle state: %v", err)
	}
}

func clearCreateIntents(t *testing.T, h *TestHelper) {
	t.Helper()
	path := filepath.Join(h.tempDir, defaults.PlanFileName)
	body, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read lifecycle plan: %v", err)
	}
	updated := strings.ReplaceAll(string(body), "    on_deploy: CREATE\n", "")
	if err := os.WriteFile(path, []byte(updated), 0644); err != nil {
		t.Fatalf("write lifecycle plan: %v", err)
	}
}

func TestServiceDelete_BlockedByLiveEndpoint(t *testing.T) {
	h := NewTestHelper(t)
	_, _, serviceID := h.setupImageServicePlan(t)
	h.Run("endpoint", "add", serviceID, "--name", "pub", "--yes").AssertSuccess(t)

	del := h.Run("service", "delete", serviceID, "--yes")
	del.AssertFailed(t)
	del.AssertContains(t, "has dependent components")
	del.AssertContains(t, "endpoint:")
}

func TestServiceDeleteRestore_ClearsDeleteIntent(t *testing.T) {
	h := NewTestHelper(t)
	projectID, imageID, serviceID := h.setupImageServicePlan(t)
	h.writeMinimalActiveState(t, projectID, serviceID, imageID, 0, 0, 0)

	h.Run("service", "delete", serviceID, "--yes").AssertSuccess(t)
	plan := h.ReadPlanFile()
	if !strings.Contains(plan, "on_deploy: DELETE") {
		t.Fatalf("expected DELETE intent on service:\n%s", plan)
	}

	h.Run("service", "restore", serviceID).AssertSuccess(t)
	plan = h.ReadPlanFile()
	if strings.Contains(plan, "on_deploy: DELETE") {
		t.Fatalf("expected DELETE cleared after restore:\n%s", plan)
	}
}

func TestServiceDelete_DeclineKeepsPlan(t *testing.T) {
	h := NewTestHelper(t)
	_, _, serviceID := h.setupImageServicePlan(t)
	before := h.ReadPlanFile()

	out := h.RunWithStdinEnv(nil, "n\n", "service", "delete", serviceID).AssertSuccess(t)
	out.AssertContains(t, "Operation cancelled")
	if after := h.ReadPlanFile(); after != before {
		t.Fatalf("service delete changed the plan after confirmation was declined")
	}
}

func TestComponentPlanOnlyDelete_RemovesGraphLeafFirst(t *testing.T) {
	h, _ := setupLifecycleGraph(t, false)

	for _, command := range [][]string{
		{"key", "delete", "team", "--yes"},
		{"endpoint", "delete", "public", "--yes"},
		{"service", "delete", "api", "--yes"},
		{"image", "delete", "bundle", "--yes"},
		{"model", "delete", "weights", "--yes"},
	} {
		out := h.Run(command...).AssertSuccess(t)
		out.AssertContains(t, "deleted from lvx-plan.yaml")
	}

	plan := h.ReadPlanFile()
	for _, empty := range []string{"models: []", "images: []", "services: []", "endpoints: []", "keys: []"} {
		if !strings.Contains(plan, empty) {
			t.Fatalf("plan missing %q after leaf-first plan-only deletion:\n%s", empty, plan)
		}
	}
}

func TestComponentCascadeRestore_RequiresParentFirst(t *testing.T) {
	h, graph := setupLifecycleGraph(t, true)

	h.Run("image", "delete", graph.imageID, "--cascade", "--yes").AssertSuccess(t)
	if got := strings.Count(h.ReadPlanFile(), "on_deploy: DELETE"); got != 4 {
		t.Fatalf("cascade DELETE intent count = %d, want 4:\n%s", got, h.ReadPlanFile())
	}

	before := h.ReadPlanFile()
	blocked := h.Run("key", "restore", graph.keyID).AssertFailed(t)
	blocked.AssertContains(t, "endpoint public")
	blocked.AssertContains(t, "restore the endpoint first")
	if after := h.ReadPlanFile(); after != before {
		t.Fatalf("blocked child restore changed plan\nbefore:\n%s\nafter:\n%s", before, after)
	}

	for _, command := range [][]string{
		{"image", "restore", graph.imageID},
		{"service", "restore", graph.serviceID},
		{"endpoint", "restore", graph.endpointID},
		{"key", "restore", graph.keyID},
	} {
		h.Run(command...).AssertSuccess(t).AssertContains(t, "restored in lvx-plan.yaml")
	}
	if strings.Contains(h.ReadPlanFile(), "on_deploy: DELETE") {
		t.Fatalf("parent-first restore left DELETE intent:\n%s", h.ReadPlanFile())
	}

	h.Run("model", "delete", graph.modelID, "--yes").AssertSuccess(t)
	h.Run("model", "restore", graph.modelID).AssertSuccess(t).AssertContains(t, "restored in lvx-plan.yaml")
}

func TestComponentDelete_DependencyBlockers(t *testing.T) {
	h, graph := setupLifecycleGraph(t, true)

	h.Run("image", "delete", graph.imageID, "--yes").AssertFailed(t).
		AssertContains(t, "service:")
	h.Run("service", "delete", graph.serviceID, "--yes").AssertFailed(t).
		AssertContains(t, "endpoint:")
	h.Run("endpoint", "delete", graph.endpointID, "--yes").AssertFailed(t).
		AssertContains(t, "key:")
}

func TestComponentRestore_NoOpMissingAndCancelledDoNotWrite(t *testing.T) {
	t.Run("not planned", func(t *testing.T) {
		h, graph := setupLifecycleGraph(t, true)
		before := h.ReadPlanFile()
		h.Run("service", "restore", graph.serviceID).AssertSuccess(t).
			AssertContains(t, "not planned for deletion")
		if after := h.ReadPlanFile(); after != before {
			t.Fatalf("no-op restore changed plan\nbefore:\n%s\nafter:\n%s", before, after)
		}
	})

	t.Run("missing references", func(t *testing.T) {
		h, _ := setupLifecycleGraph(t, true)
		before := h.ReadPlanFile()
		for _, kind := range []string{"model", "image", "service", "endpoint", "key"} {
			h.Run(kind, "delete", "missing", "--yes").AssertFailed(t).AssertContains(t, "not found")
			h.Run(kind, "restore", "missing").AssertFailed(t).AssertContains(t, "not found")
		}
		if after := h.ReadPlanFile(); after != before {
			t.Fatalf("missing-reference commands changed plan\nbefore:\n%s\nafter:\n%s", before, after)
		}
	})

	t.Run("ambiguous reference", func(t *testing.T) {
		h, _ := setupLifecycleGraph(t, true)
		h.injectModelIntoPlanYAML(t, "mdl-life0002", "weights-two", "org/model-two")
		before := h.ReadPlanFile()
		h.Run("model", "delete", "mdl-life", "--yes").AssertFailed(t).
			AssertContains(t, "ambiguous")
		if after := h.ReadPlanFile(); after != before {
			t.Fatalf("ambiguous-reference command changed plan\nbefore:\n%s\nafter:\n%s", before, after)
		}
	})

	t.Run("cancelled delete", func(t *testing.T) {
		h, _ := setupLifecycleGraph(t, false)
		before := h.ReadPlanFile()
		h.RunWithStdin("n\n", "key", "delete", "team").AssertSuccess(t).
			AssertContains(t, "Operation cancelled")
		if after := h.ReadPlanFile(); after != before {
			t.Fatalf("cancelled delete changed plan\nbefore:\n%s\nafter:\n%s", before, after)
		}
	})
}

func TestComponentRestore_BlockedWhileProjectDeletePending(t *testing.T) {
	h, graph := setupLifecycleGraph(t, true)
	h.Run("image", "delete", graph.imageID, "--cascade", "--yes").AssertSuccess(t)

	planPath := filepath.Join(h.tempDir, defaults.PlanFileName)
	body, err := os.ReadFile(planPath)
	if err != nil {
		t.Fatal(err)
	}
	body = []byte(strings.Replace(string(body), "name: lifecycle\n", "name: lifecycle\non_deploy: DELETE\n", 1))
	if err := os.WriteFile(planPath, body, 0644); err != nil {
		t.Fatal(err)
	}
	before := h.ReadPlanFile()

	h.Run("image", "restore", graph.imageID).AssertFailed(t).
		AssertContains(t, "project is planned for deletion")
	if after := h.ReadPlanFile(); after != before {
		t.Fatalf("project-delete restore guard changed plan\nbefore:\n%s\nafter:\n%s", before, after)
	}
}

func TestComponentRestore_BlockedAfterDeleteStarted(t *testing.T) {
	h, graph := setupLifecycleGraph(t, true)
	h.Run("image", "delete", graph.imageID, "--cascade", "--yes").AssertSuccess(t)

	statePath := filepath.Join(h.tempDir, defaults.StateFileName)
	body, err := os.ReadFile(statePath)
	if err != nil {
		t.Fatal(err)
	}
	active := fmt.Sprintf("  - id: %s\n    name: api\n    status: ACTIVE\n", graph.serviceID)
	deleting := fmt.Sprintf("  - id: %s\n    name: api\n    status: DELETING\n    aws:\n      deploy_journal:\n        version: 1\n        operation: delete\n        attempt: 1\n        status: failed\n", graph.serviceID)
	updated := strings.Replace(string(body), active, deleting, 1)
	if updated == string(body) {
		t.Fatalf("service state fixture not found:\n%s", body)
	}
	if err := os.WriteFile(statePath, []byte(updated), 0644); err != nil {
		t.Fatal(err)
	}
	before := h.ReadPlanFile()

	h.Run("service", "restore", graph.serviceID).AssertFailed(t).
		AssertContains(t, "deletion has already started").
		AssertContains(t, "lvx deploy")
	if after := h.ReadPlanFile(); after != before {
		t.Fatalf("started-delete restore changed plan\nbefore:\n%s\nafter:\n%s", before, after)
	}
}

func TestComponentDelete_AllowedWhileProjectDeletePending(t *testing.T) {
	h, graph := setupLifecycleGraph(t, true)
	planPath := filepath.Join(h.tempDir, defaults.PlanFileName)
	body, err := os.ReadFile(planPath)
	if err != nil {
		t.Fatal(err)
	}
	body = []byte(strings.Replace(string(body), "name: lifecycle\n", "name: lifecycle\non_deploy: DELETE\n", 1))
	if err := os.WriteFile(planPath, body, 0644); err != nil {
		t.Fatal(err)
	}

	h.Run("key", "delete", graph.keyID, "--yes").AssertSuccess(t).
		AssertContains(t, "planned for deletion in lvx-plan.yaml")
	plan := h.ReadPlanFile()
	if strings.Count(plan, "on_deploy: DELETE") != 2 {
		t.Fatalf("expected project and key DELETE intents:\n%s", plan)
	}
}
