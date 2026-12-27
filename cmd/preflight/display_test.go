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

package preflight

import (
	"bytes"
	"strings"
	"testing"

	"lvx-deploy/internal/clioutput"
	plantypes "lvx-deploy/internal/types/plan"
	"lvx-deploy/internal/types/state"
)

func TestPreflightProgressivePageWithCapacityLines(t *testing.T) {
	var stdout, stderr bytes.Buffer
	cp := clioutput.NewTestConsolePresenter(&stdout, &stderr)
	sty := cp.Styles()
	cliSession := clioutput.AsSession(cp)

	planPrj := plantypes.Project{
		ID:   "prj-test",
		Name: "demo",
		Provider: plantypes.Provider{
			AWS: &plantypes.ProviderAWS{Region: "us-west-1"},
		},
	}
	statePrj := state.Project{
		ID: "prj-test",
		Provider: state.ProjectProvider{
			AWS: &state.ProviderAWS{AccountID: "111122223333"},
		},
	}
	header := clioutput.CommandHeaderFromProjects(sty, "Preflight", planPrj, statePrj)

	sum := &summary{
		Overall:     "READY",
		Region:      "us-west-1",
		Account:     "111122223333",
		FailedCount: 0,
		WarnCount:   0,
		Checks: []PreflightResult{
			{Group: preflightGroupAuthentication, Name: "Identity", Status: "OK", Detail: "sts:GetCallerIdentity"},
		},
	}
	successEntries := []clioutput.HeaderEntry{
		{Key: "Provider", Value: "aws"},
		{Key: "Region", Value: sum.Region},
		{Key: "Account", Value: sum.Account},
	}
	body := formatPreflightSuccessText(sty, planPrj.Name, planPrj.ID, successEntries, sum, true)

	notes := []string{
		clioutput.ResolvingAWSCredentialsLine(),
		clioutput.QuotaFetchLine("us-west-1"),
		clioutput.QuotaUsageLine("us-west-1"),
		clioutput.RunningPreflightChecksLine(),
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
	if strings.Count(stdout.String(), "LVX Deploy Preflight") != 1 {
		t.Fatalf("duplicate header:\n%s", stdout.String())
	}
}
