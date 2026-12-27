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
	"testing"

	"lvx-deploy/internal/clioutput"
	"lvx-deploy/internal/clioutput/styles"
	"lvx-deploy/internal/deploy"
	"lvx-deploy/internal/orphan"
)

func TestFormatAuditOrphansFoundGolden(t *testing.T) {
	sty := styles.New(false)
	result := &orphan.ScanResult{
		Region:      "us-west-2",
		Scanned:     128,
		OrphanCount: 2,
		Records: []orphan.Record{
			{ComponentID: "srv-orphan01", ResourceType: "security_group", ResourceID: "sg-0abc1234567890def"},
			{ComponentID: "srv-orphan02", ResourceType: "iam_role", ResourceID: "lvx-srv-orphan02"},
		},
	}
	got, err := FormatAuditReport(sty, "demo", "prj-test", "us-west-2", "123456789012", result, nil, false)
	if err != nil {
		t.Fatal(err)
	}
	clioutput.AssertDocumentInvariants(t, "audit_orphans_found", got)
	clioutput.AssertGolden(t, "audit_orphans_found", got)
}

func TestFormatAuditOrphansStaleJournalGolden(t *testing.T) {
	sty := styles.New(false)
	result := &orphan.ScanResult{
		Region:      "us-west-2",
		Scanned:     64,
		OrphanCount: 1,
		Records: []orphan.Record{
			{ComponentID: "srv-leak001", ResourceType: "target_group", ResourceID: "arn:aws:elasticloadbalancing:us-west-2:123:targetgroup/lvx-leak/abc"},
		},
	}
	stale := []deploy.StaleJournalEntry{{
		ComponentKind: "network",
		ComponentID:   "prj-test",
		ResourceKey:   "nat_eip_0",
		ResourceRef:   "eipalloc-stale00001",
	}}
	got, err := FormatAuditReport(sty, "demo", "prj-test", "us-west-2", "123456789012", result, stale, false)
	if err != nil {
		t.Fatal(err)
	}
	clioutput.AssertDocumentInvariants(t, "audit_orphans_stale_journal", got)
	clioutput.AssertGolden(t, "audit_orphans_stale_journal", got)
}

func TestFormatPruneCleanGolden(t *testing.T) {
	sty := styles.New(false)
	result := &orphan.ScanResult{
		Region:      "us-west-2",
		Scanned:     42,
		OrphanCount: 0,
	}
	got, err := FormatPruneScanReport(sty, "demo", "prj-test", "us-west-2", "123456789012", "", result, false)
	if err != nil {
		t.Fatal(err)
	}
	clioutput.AssertDocumentInvariants(t, "prune_clean", got)
	clioutput.AssertGolden(t, "prune_clean", got)
}

func TestFormatPruneOrphansPreviewGolden(t *testing.T) {
	sty := styles.New(false)
	result := &orphan.ScanResult{
		Region:      "us-west-2",
		Scanned:     96,
		OrphanCount: 2,
		Records: []orphan.Record{
			{ComponentID: "srv-orphan01", ResourceType: "security_group", ResourceID: "sg-0abc1234567890def"},
			{ComponentID: "srv-orphan01", ResourceType: "launch_template", ResourceID: "lt-0123456789abcdef0"},
		},
	}
	got, err := FormatPruneScanReport(sty, "demo", "prj-test", "us-west-2", "123456789012", "", result, false)
	if err != nil {
		t.Fatal(err)
	}
	clioutput.AssertDocumentInvariants(t, "prune_orphans_preview", got)
	clioutput.AssertGolden(t, "prune_orphans_preview", got)
}
