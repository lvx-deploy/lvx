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

package plan

import (
	"strings"
	"testing"
	"time"

	"lvx-deploy/internal/clioutput"
	"lvx-deploy/internal/clioutput/styles"
	"lvx-deploy/internal/planner"
	"lvx-deploy/internal/types/common"
	plantypes "lvx-deploy/internal/types/plan"
)

func TestProjectModelForPlanDiff_OmitsResolved(t *testing.T) {
	op := planner.Operation{
		Action:        common.ActionStaging,
		ComponentType: common.ComponentKindModel,
	}
	entry := plantypes.Model{
		Component: plantypes.Component{Name: "demo", ID: "mdl-test", OnDeploy: common.ActionCreate},
		Ref:       "Qwen/Qwen-Image-2.1",
		Resolved: &plantypes.ModelResolution{
			ResolvedAt: time.Now(),
			Source:     common.ModelSource{Type: common.ModelSourceTypeHuggingFace},
		},
	}
	got := projectEntryForPlanDiff(op, entry).(planDiffModelYAML)
	if got.Name != "demo" || got.ID != "mdl-test" || got.Ref != "Qwen/Qwen-Image-2.1" {
		t.Fatalf("got %+v", got)
	}
	plain := styles.New(false)
	diff, err := clioutput.FormatPlanEntryChange(plain, nil, got)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(diff, "resolved:") {
		t.Fatalf("expected minimal model diff, got %q", diff)
	}
}

func TestProjectNetworkEdgeForPlanDiff_NoFoundation(t *testing.T) {
	op := planner.Operation{
		ComponentType: common.ComponentKindNetwork,
		ComponentID:   planner.NetworkEdgeComponentID,
		Action:        common.ActionCreate,
	}
	entry := plantypes.Network{
		Foundation: plantypes.NetworkFoundation{Cidr: "", ZoneCount: 0},
		Edge: plantypes.NormalizeNetworkEdge(plantypes.NetworkEdge{
			OnDeploy: common.ActionCreate,
			Enabled:  true,
		}),
	}
	got := projectEntryForPlanDiff(op, entry).(planDiffNetworkEdgeYAML)
	plain := styles.New(false)
	diff, err := clioutput.FormatPlanEntryChange(plain, nil, got)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(diff, "foundation:") {
		t.Fatalf("edge diff must not include foundation: %q", diff)
	}
	if !strings.Contains(diff, "enabled: true") {
		t.Fatalf("expected edge body: %q", diff)
	}
}

func TestProjectServiceForPlanDiff_MinimalCreate(t *testing.T) {
	op := planner.Operation{
		Action:        common.ActionCreate,
		ComponentType: common.ComponentKindService,
	}
	entry := plantypes.Service{
		Component:          plantypes.Component{Name: "tiny2", ID: "srv-x", OnDeploy: common.ActionCreate},
		ImageID:            "img-y",
		TensorParallelSize: 1,
		Scaling:            plantypes.ServiceScaling{MinInstances: 1, MaxInstances: 1, ConcurrencyTarget: 1.8},
	}
	got := projectEntryForPlanDiff(op, entry).(planDiffServiceYAML)
	if got.Name != "tiny2" || got.ID != "srv-x" || got.ImageID != "img-y" || got.TensorParallelSize != 1 {
		t.Fatalf("got %+v", got)
	}
	if got.Scaling.MinInstances != 1 {
		t.Fatalf("scaling: %+v", got.Scaling)
	}
}
