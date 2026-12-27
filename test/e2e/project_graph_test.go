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

func TestProjectGraph_PlanShowsComponentPipeline(t *testing.T) {
	h := NewTestHelper(t)
	h.InitProject("demo", "us-west-2").AssertSuccess(t)

	modelID := idUtil.NewModelID()
	h.injectModelIntoPlanYAML(t, modelID, "tiny", "meta-llama/Llama-3-8B")

	imageID := idUtil.NewImageID()
	h.injectImageIntoPlan(t, imageID, "bundle", modelID)
	plan := h.ReadPlanFile()
	if !strings.Contains(plan, "model_id: "+modelID) {
		t.Fatalf("expected image to reference injected model:\n%s", plan)
	}

	addSvc := h.Run("service", "add", "bundle", "--name", "api", "--yes").AssertSuccess(t)
	serviceID := h.ExtractIDFromOutput(addSvc.Output)
	if serviceID == "" {
		t.Fatal("missing service id")
	}

	addEpt := h.Run("endpoint", "add", serviceID, "--name", "public", "--with-key", "--yes").AssertSuccess(t)
	endpointID := h.ExtractIDFromOutput(addEpt.Output)
	keyIDs := h.ExtractAllIDsFromOutput(addEpt.Output)
	var keyID string
	for _, id := range keyIDs {
		if strings.HasPrefix(id, idUtil.KeyIDPrefix+"-") {
			keyID = id
			break
		}
	}
	if endpointID == "" || keyID == "" {
		t.Fatalf("missing endpoint or key id in output:\n%s", addEpt.Output)
	}

	planOut := h.Run("plan").AssertSuccess(t)
	for _, want := range []string{
		"Create service",
		"Create endpoint",
		"Create key",
	} {
		planOut.AssertContains(t, want)
	}

	verbose := h.Run("plan", "--verbose").AssertSuccess(t)
	for _, want := range []string{
		"Order of Operations",
		"Stage model",
		"Build image",
		"Create auto-scaling group",
		"Create endpoint",
		"Create key",
	} {
		verbose.AssertContains(t, want)
	}

	planFile := h.ReadPlanFile()
	for _, id := range []string{serviceID, endpointID, keyID} {
		if !strings.Contains(planFile, id) {
			t.Fatalf("plan missing %q:\n%s", id, planFile)
		}
	}
}
