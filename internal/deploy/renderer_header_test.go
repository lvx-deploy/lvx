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

	"lvx-deploy/internal/repository"
	"lvx-deploy/internal/types"
	"lvx-deploy/internal/types/plan"
	"lvx-deploy/internal/types/state"
)

func TestDeployAWSHeaderEntries(t *testing.T) {
	project := &types.Project{
		Provider: plan.Provider{AWS: &plan.ProviderAWS{Region: "us-west-2"}},
	}
	stateProject := testObserved(&types.Project{
		StateProvider: state.ProjectProvider{AWS: &state.ProviderAWS{AccountID: "123456789012"}},
	})
	snapshot := repository.RuntimeFromState(*stateProject)
	entries := DeployAWSHeaderEntries(project, &snapshot)
	if len(entries) != 3 {
		t.Fatalf("entries = %#v", entries)
	}
}

func TestPrintDeployCommandHeader_SkipsWhenPlanAlreadyPrinted(t *testing.T) {
	r, buf := testRenderer(false)
	o := &Orchestrator{
		renderer:                r,
		DocumentHeaderContinued: true,
		Project:                 &types.Project{Name: "demo", ID: "prj-test"},
	}
	o.printDeployCommandHeader(false)
	if buf.Len() != 0 {
		t.Fatalf("expected no deploy header after plan output: %q", buf.String())
	}
}
