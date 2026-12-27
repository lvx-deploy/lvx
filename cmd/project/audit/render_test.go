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

package audit

import (
	"strings"
	"testing"

	"lvx-deploy/internal/clioutput"
	"lvx-deploy/internal/clioutput/styles"
	"lvx-deploy/internal/orphan"
	orphanreport "lvx-deploy/internal/orphan/report"
)

func TestFormatAuditCleanReportGolden(t *testing.T) {
	sty := styles.New(false)
	got := orphanreport.FormatAuditCleanReport(sty, "demo", "prj-test", "us-west-2", 42)
	clioutput.AssertDocumentInvariants(t, "clean", got)
	clioutput.AssertGolden(t, "clean", got)
}

func TestFormatAuditStaleJournalResult(t *testing.T) {
	sty := styles.New(false)
	result := orphanreport.FormatAuditResultFooter(sty, &orphan.ScanResult{Scanned: 42}, 1)
	if !strings.Contains(result, "STALE JOURNAL REFERENCES") {
		t.Fatalf("result = %q", result)
	}
	if !strings.Contains(result, "1 stale journal references") {
		t.Fatalf("result = %q", result)
	}
}

func TestFormatAuditNextSteps(t *testing.T) {
	sty := styles.New(false)
	one := orphanreport.FormatAuditNextSteps(sty, "us-west-2", []string{"srv-1"}, false)
	if !strings.Contains(one, "lvx project prune") || !strings.Contains(one, "us-west-2") {
		t.Fatalf("expected prune-all hint: %q", one)
	}
	if strings.Contains(one, "component-id") {
		t.Fatalf("single component should omit by-id hint: %q", one)
	}
	multi := orphanreport.FormatAuditNextSteps(sty, "us-west-2", []string{"srv-1", "srv-2"}, false)
	if !strings.Contains(multi, "component-id") {
		t.Fatalf("expected by-component hint: %q", multi)
	}
	clioutput.AssertDocumentInvariants(t, "next_steps_multi", multi)
	clioutput.AssertGolden(t, "next_steps_multi", multi)
}
