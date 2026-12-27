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

package deploy

import (
	"testing"

	"lvx-deploy/internal/types/common"
	"lvx-deploy/internal/types/plan"
	"lvx-deploy/internal/types/state"
)

func TestOrchestratorDesiredAssetsDoNotAliasInput(t *testing.T) {
	desired := plan.Project{ID: "prj-test1234", Provider: plan.Provider{AWS: &plan.ProviderAWS{OperatorRoles: []string{"role-original"}}},
		Models: []plan.Model{{Component: plan.ComponentID("mdl-test"), Resolved: &plan.ModelResolution{Source: common.ModelSource{HuggingFace: &common.ModelSourceHuggingFace{SafetensorsParametersByDtype: map[string]int64{"F16": 1}}}}}},
		Images: []plan.Image{{Component: plan.ComponentID("img-test"), Resolved: &plan.ImageResolution{GPU: &plan.ImageGPU{Model: "original"}}}},
	}
	o, err := NewOrchestrator(&desired, &state.Project{ID: desired.ID})
	if err != nil {
		t.Fatal(err)
	}
	o.Project.Provider.AWS.OperatorRoles[0] = "role-changed"
	o.Project.Assets.Models[0].Resolved.Source.HuggingFace.SafetensorsParametersByDtype["F16"] = 2
	o.Project.Assets.Images[0].Resolved.GPU.Model = "changed"
	if desired.Provider.AWS.OperatorRoles[0] != "role-original" || desired.Models[0].Resolved.Source.HuggingFace.SafetensorsParametersByDtype["F16"] != 1 || desired.Images[0].Resolved.GPU.Model != "original" {
		t.Fatal("runtime plan aliases the caller's desired project")
	}
	if err := o.RefreshMergedProject(desired); err != nil {
		t.Fatal(err)
	}
	o.Project.Assets.Models[0].Resolved.Source.HuggingFace.SafetensorsParametersByDtype["F16"] = 3
	if desired.Models[0].Resolved.Source.HuggingFace.SafetensorsParametersByDtype["F16"] != 1 {
		t.Fatal("refreshed runtime plan aliases the caller's desired project")
	}
}
