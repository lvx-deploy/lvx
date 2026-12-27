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

package project

import (
	"strings"
	"testing"

	"lvx-deploy/internal/clioutput"
	"lvx-deploy/internal/types"
	"lvx-deploy/internal/types/common"
)

func TestPresentProjectDeletePlanOutcome_NoTripleBlank(t *testing.T) {
	mp := clioutput.NewMockPresenter()
	project := types.Project{
		ID:       "prj-test",
		Name:     "demo",
		OnDeploy: common.ActionDelete,
	}
	planned := []CascadePlannedComponent{{
		Kind:        common.ComponentKindProject,
		ID:          project.ID,
		Name:        project.Name,
		BeforeEntry: planpreviewProjectShell(project.Name, project.ID, ""),
	}}
	PresentProjectDeletePlanOutcome(mp, planned, &project)

	var got strings.Builder
	for _, w := range mp.Writes {
		got.WriteString(w)
	}
	out := got.String()
	if strings.Contains(out, "\n\n\n") {
		t.Fatalf("unexpected triple blank rows:\n%q", out)
	}
	if strings.Count(out, "Run `lvx plan`") != 1 {
		t.Fatalf("expected plan hint once:\n%q", out)
	}
	if strings.Count(out, "Run `lvx deploy`") != 1 {
		t.Fatalf("expected deploy hint once:\n%q", out)
	}
	if !strings.Contains(out, "+ on_deploy: DELETE") {
		t.Fatalf("expected project shell on_deploy in post-mutation diff:\n%q", out)
	}
}

func planpreviewProjectShell(name, id string, onDeploy common.Action) any {
	return struct {
		Name     string        `yaml:"name"`
		ID       string        `yaml:"id"`
		OnDeploy common.Action `yaml:"on_deploy,omitempty"`
	}{
		Name:     name,
		ID:       id,
		OnDeploy: onDeploy,
	}
}
