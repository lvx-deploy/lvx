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

package report

import (
	"bytes"
	"strings"
	"testing"

	"lvx-deploy/internal/clioutput"
	"lvx-deploy/internal/clioutput/styles"
	"lvx-deploy/internal/orphan"
)

func TestFormatAuditReportOmitHeaderMatchesBodySplit(t *testing.T) {
	t.Parallel()
	sty := styles.New(false)
	result := &orphan.ScanResult{
		Region:      "us-west-2",
		Scanned:     42,
		OrphanCount: 0,
	}
	full, err := FormatAuditReport(sty, "demo", "prj-test", "us-west-2", "123456789012", result, nil, false)
	if err != nil {
		t.Fatal(err)
	}
	body, err := FormatAuditReport(sty, "demo", "prj-test", "us-west-2", "123456789012", result, nil, true)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(body, "LVX Deploy Audit") {
		t.Fatalf("body repeats header:\n%s", body)
	}
	if strings.Count(full, "LVX Deploy Audit") != 1 {
		t.Fatalf("full document header count:\n%s", full)
	}
	trim := func(s string) string { return strings.TrimRight(s, "\n") }
	if !strings.HasSuffix(trim(full), trim(body)) {
		t.Fatalf("full should end with omit-header body\nfull=%q\nbody=%q", full, body)
	}
}

func TestAuditCompactPageWithoutActivityMatchesSingleWrite(t *testing.T) {
	t.Parallel()
	sty := styles.New(false)
	result := &orphan.ScanResult{Region: "us-west-2", Scanned: 42, OrphanCount: 0}
	full, err := FormatAuditReport(sty, "demo", "prj-test", "us-west-2", "123456789012", result, nil, false)
	if err != nil {
		t.Fatal(err)
	}
	body, err := FormatAuditReport(sty, "demo", "prj-test", "us-west-2", "123456789012", result, nil, true)
	if err != nil {
		t.Fatal(err)
	}
	header := CommandHeaderCompact(sty, "Audit", "demo", "prj-test", "us-west-2", "123456789012")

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

func TestAuditProgressivePageWithScanLines(t *testing.T) {
	var stdout, stderr bytes.Buffer
	cp := clioutput.NewTestConsolePresenter(&stdout, &stderr)
	sty := cp.Styles()
	cliSession := clioutput.AsSession(cp)

	header := CommandHeaderCompact(sty, "Audit", "demo", "prj-test", "us-west-2", "123456789012")
	result := &orphan.ScanResult{Region: "us-west-2", Scanned: 10, OrphanCount: 0}
	body, err := FormatAuditReport(sty, "demo", "prj-test", "us-west-2", "123456789012", result, nil, true)
	if err != nil {
		t.Fatal(err)
	}

	notes := []string{
		clioutput.ResolvingAWSCredentialsLine(),
		clioutput.ScanningManagedResourcesLine("us-west-2"),
		clioutput.CheckingDeployJournalsLine(),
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
	if strings.Count(stdout.String(), "LVX Deploy Audit") != 1 {
		t.Fatalf("duplicate header:\n%s", stdout.String())
	}
}
