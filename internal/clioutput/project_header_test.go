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

package clioutput

import (
	"testing"

	"lvx-deploy/internal/clioutput/styles"
	plantypes "lvx-deploy/internal/types/plan"
	"lvx-deploy/internal/types/state"
)

func TestCommandHeaderFromProjects(t *testing.T) {
	sty := styles.New(false)
	planPrj := plantypes.Project{
		Name: " demo ",
		ID:   " prj-test ",
		Provider: plantypes.Provider{
			AWS: &plantypes.ProviderAWS{Region: " eu-west-1 "},
		},
	}
	statePrj := state.Project{
		Provider: state.ProjectProvider{
			AWS: &state.ProviderAWS{AccountID: " 111 "},
		},
	}
	got := CommandHeaderFromProjects(sty, "Audit", planPrj, statePrj)
	want := "LVX Deploy Audit\ndemo (prj-test) • AWS eu-west-1 (111)"
	if got != want {
		t.Fatalf("got %q\nwant %q", got, want)
	}
}

func TestCommandHeaderFromProjectsOmitsCloudWithoutAWS(t *testing.T) {
	sty := styles.New(false)
	got := CommandHeaderFromProjects(sty, "Plan", plantypes.Project{Name: "demo", ID: "prj-test"}, state.Project{})
	want := "LVX Deploy Plan\ndemo (prj-test)"
	if got != want {
		t.Fatalf("got %q\nwant %q", got, want)
	}
}

func TestCommandHeaderFromProjectsProductOnly(t *testing.T) {
	sty := styles.New(false)
	planPrj := plantypes.Project{
		Name:     "demo",
		ID:       "prj-test",
		Provider: plantypes.Provider{AWS: &plantypes.ProviderAWS{Region: "us-west-2"}},
	}
	got := CommandHeaderFromProjects(sty, "", planPrj, state.Project{})
	want := "LVX Deploy\ndemo (prj-test) • AWS us-west-2"
	if got != want {
		t.Fatalf("got %q\nwant %q", got, want)
	}
}
