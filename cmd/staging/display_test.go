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

package staging

import (
	"bytes"
	"strings"
	"testing"

	"lvx-deploy/internal/clioutput"
	"lvx-deploy/internal/clioutput/styles"
	plantypes "lvx-deploy/internal/types/plan"
	"lvx-deploy/internal/types/state"
)

func TestStagingProgressivePageWithActivityLines(t *testing.T) {
	var stdout, stderr bytes.Buffer
	cp := clioutput.NewTestConsolePresenter(&stdout, &stderr)
	sty := cp.Styles()
	cliSession := clioutput.AsSession(cp)

	planPrj := plantypes.Project{
		ID:   "prj-test",
		Name: "demo",
		Provider: plantypes.Provider{
			AWS: &plantypes.ProviderAWS{Region: "us-west-2"},
		},
	}
	statePrj := state.Project{
		ID:   "prj-test",
		Name: "demo",
		Provider: state.ProjectProvider{
			AWS: &state.ProviderAWS{Region: "us-west-2", AccountID: "123456789012"},
		},
	}
	header := clioutput.CommandHeaderFromProjects(sty, "Staging", planPrj, statePrj)
	body := FormatStagingStatus(sty, statePrj, nil, true, false)

	notes := []string{
		clioutput.ResolvingAWSCredentialsLine(),
		clioutput.ReconcilingStagingQueuesLine(),
	}
	page := clioutput.NewCompactPage(cliSession)
	if err := page.Start(header); err != nil {
		t.Fatal(err)
	}
	for _, line := range notes {
		page.Note(line)
	}
	if err := page.Finish(body); err != nil {
		t.Fatal(err)
	}

	want := header + "\n\n" + strings.Join(notes, "\n") + "\n\n" + body
	if got := stdout.String(); got != want {
		t.Fatalf("got %q\nwant %q", got, want)
	}
	if strings.Count(stdout.String(), "LVX Deploy Staging") != 1 {
		t.Fatalf("duplicate header:\n%s", stdout.String())
	}
}

func TestStagingCompactPageWithoutActivityMatchesSingleWrite(t *testing.T) {
	t.Parallel()
	sty := styles.New(false)
	statePrj := state.Project{
		Name: "demo",
		ID:   "prj-test",
		Provider: state.ProjectProvider{
			AWS: &state.ProviderAWS{Region: "us-west-2", AccountID: "123456789012"},
		},
	}
	full := FormatStagingStatus(sty, statePrj, nil, false, false)
	body := FormatStagingStatus(sty, statePrj, nil, true, false)
	header := clioutput.CommandHeaderFromProjects(sty, "Staging", stagingPlanView(statePrj), statePrj)

	var stdout, stderr bytes.Buffer
	cp := clioutput.NewTestConsolePresenter(&stdout, &stderr)
	page := clioutput.NewCompactPage(clioutput.AsSession(cp))
	if err := page.Start(header); err != nil {
		t.Fatal(err)
	}
	if err := page.Finish(body); err != nil {
		t.Fatal(err)
	}
	if got, want := stdout.String(), full; got != want {
		t.Fatalf("progressive =\n%q\nsingle write =\n%q", got, want)
	}
}
