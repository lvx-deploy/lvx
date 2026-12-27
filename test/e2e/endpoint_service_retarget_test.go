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

func TestEndpointEdit_ServiceRetargetUpdatesPlan(t *testing.T) {
	h := NewTestHelper(t)
	_, _, serviceV1 := h.setupImageServicePlan(t)

	addEpt := h.Run("endpoint", "add", serviceV1, "--name", "public", "--yes").AssertSuccess(t)
	endpointID := h.ExtractIDFromOutput(addEpt.Output)
	if endpointID == "" {
		t.Fatalf("missing endpoint id:\n%s", addEpt.Output)
	}

	imageV2 := idUtil.NewImageID()
	h.injectImageIntoPlan(t, imageV2, "bundle-v2", "")
	addSvc2 := h.Run("service", "add", "bundle-v2", "--name", "api-v2", "--yes").AssertSuccess(t)
	serviceV2 := h.ExtractIDFromOutput(addSvc2.Output)
	if serviceV2 == "" {
		t.Fatalf("missing second service id:\n%s", addSvc2.Output)
	}

	edit := h.Run("endpoint", "edit", "public", "--service", "api-v2").AssertSuccess(t)
	edit.AssertContains(t, "will route to the new service after `lvx deploy`")
	edit.AssertContains(t, "service_id:")
	edit.AssertContains(t, "api-v2 (")

	plan := h.ReadPlanFile()
	if !strings.Contains(plan, "id: "+endpointID) {
		t.Fatalf("plan missing endpoint %s:\n%s", endpointID, plan)
	}
	if !strings.Contains(plan, "service_id: "+serviceV2) {
		t.Fatalf("plan missing service_id %s after retarget:\n%s", serviceV2, plan)
	}
	if strings.Contains(plan, "service_id: "+serviceV1) {
		t.Fatalf("plan still references old service %s:\n%s", serviceV1, plan)
	}
}
