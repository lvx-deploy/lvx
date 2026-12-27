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
	"strings"
	"testing"
	"time"

	"lvx-deploy/internal/clioutput/styles"
	"lvx-deploy/internal/planpreview"
	"lvx-deploy/internal/types/common"
	"lvx-deploy/internal/types/plan"
)

func TestFormatPlanEntryChange_Add(t *testing.T) {
	entry := plan.Model{
		Component: plan.Component{
			Name:     "tinyll4",
			ID:       "mdl-test0001",
			OnDeploy: common.ActionCreate,
			Meta: common.ComponentMeta{
				CreatedAt: time.Date(2026, 10, 4, 20, 25, 31, 0, time.UTC),
			},
		},
		Ref: "TinyLlama/TinyLlama-1.1B-Chat-v1.0",
	}

	plain := styles.New(false)
	got, err := FormatPlanEntryChange(plain, nil, entry)
	if err != nil {
		t.Fatalf("FormatPlanEntryChange: %v", err)
	}
	lines := strings.Split(strings.TrimSuffix(got, "\n"), "\n")
	if len(lines) < 3 {
		t.Fatalf("expected multiple lines, got %q", got)
	}
	for i, line := range lines {
		if !strings.HasPrefix(line, "+ ") {
			t.Fatalf("line %d: want \"+ \" prefix, got %q", i, line)
		}
		rest := line[2:]
		if i == 0 && rest != "name: tinyll4" {
			t.Fatalf("first line body = %q", rest)
		}
		if i == 1 && rest != "id: mdl-test0001" {
			t.Fatalf("second line body = %q", rest)
		}
		if i == 2 && rest != "on_deploy: CREATE" {
			t.Fatalf("third line body = %q", rest)
		}
	}

	colored := styles.New(true)
	gotColored, err := FormatPlanEntryChange(colored, nil, entry)
	if err != nil {
		t.Fatalf("FormatPlanEntryChange colored: %v", err)
	}
	if gotColored == got {
		t.Fatal("expected styled output to differ from plain when colors enabled")
	}
	if !strings.Contains(gotColored, "name: tinyll4") {
		t.Fatalf("styled output missing yaml body: %q", gotColored)
	}
}

func TestFormatPlanEntryChange_ServiceIDWithLabels(t *testing.T) {
	before := plan.Endpoint{
		Component: plan.Component{Name: "public", ID: "ept-test0001", OnDeploy: common.ActionUpdate},
		ServiceID: "srv-old1234",
	}
	after := before
	after.ServiceID = "srv-new5678"

	label := func(id string) string {
		switch id {
		case "srv-old1234":
			return "api-v1 (srv-old1234)"
		case "srv-new5678":
			return "api-v2 (srv-new5678)"
		default:
			return id
		}
	}

	plain := styles.New(false)
	got, err := FormatPlanEntryChange(plain, before, after, WithServiceIDLabel(label))
	if err != nil {
		t.Fatalf("FormatPlanEntryChange: %v", err)
	}
	want := "~ service_id: api-v1 (srv-old1234) -> api-v2 (srv-new5678)"
	if !strings.Contains(got, want) {
		t.Fatalf("expected %q in diff, got %q", want, got)
	}
}

func TestFormatPlanEntryChange_EditName(t *testing.T) {
	created := time.Date(2026, 10, 4, 20, 25, 31, 0, time.UTC)
	before := plan.Model{
		Component: plan.Component{
			Name:     "tinyll4",
			ID:       "mdl-test0001",
			OnDeploy: common.ActionCreate,
			Meta:     common.ComponentMeta{CreatedAt: created},
		},
		Ref: "org/model",
	}
	after := before
	after.Name = "new-tinyll4"

	plain := styles.New(false)
	got, err := FormatPlanEntryChange(plain, before, after)
	if err != nil {
		t.Fatalf("FormatPlanEntryChange: %v", err)
	}
	if !strings.Contains(got, "~ name: tinyll4 -> new-tinyll4") {
		t.Fatalf("expected scalar change line, got %q", got)
	}
	if !strings.Contains(got, "  id: mdl-test0001") {
		t.Fatalf("expected context id line, got %q", got)
	}
}

func TestFormatPlanEntryChange_SoftDelete(t *testing.T) {
	created := time.Date(2026, 10, 4, 20, 25, 31, 0, time.UTC)
	before := plan.Model{
		Component: plan.Component{
			Name: "tinyll4",
			ID:   "mdl-test0001",
			Meta: common.ComponentMeta{CreatedAt: created},
		},
		Ref: "org/model",
	}
	after := before
	after.OnDeploy = common.ActionDelete

	plain := styles.New(false)
	got, err := FormatPlanEntryChange(plain, before, after)
	if err != nil {
		t.Fatalf("FormatPlanEntryChange: %v", err)
	}
	if !strings.Contains(got, "+ on_deploy: DELETE") {
		t.Fatalf("expected added on_deploy line, got %q", got)
	}
	if !strings.Contains(got, "  name: tinyll4") {
		t.Fatalf("expected context name line, got %q", got)
	}
}

func TestFormatPlanEntryChange_HardRemove(t *testing.T) {
	entry := plan.Model{
		Component: plan.Component{
			Name:     "tinyll4",
			ID:       "mdl-test0001",
			OnDeploy: common.ActionCreate,
		},
		Ref: "org/model",
	}

	plain := styles.New(false)
	got, err := FormatPlanEntryChange(plain, entry, nil)
	if err != nil {
		t.Fatalf("FormatPlanEntryChange: %v", err)
	}
	lines := strings.Split(strings.TrimSuffix(got, "\n"), "\n")
	for _, line := range lines {
		if !strings.HasPrefix(line, "- ") {
			t.Fatalf("expected \"- \" prefix on every line, got %q", line)
		}
	}
}

func TestFormatPlanEntryChange_KeyRotate(t *testing.T) {
	before := plan.Key{
		Component: plan.Component{
			Name: "api",
			ID:   "key-test0001",
		},
		EndpointID:      "ept-test0001",
		RateLimitPerMin: 100,
	}
	after := before
	after.OnDeploy = common.ActionRotate

	plain := styles.New(false)
	got, err := FormatPlanEntryChange(plain, before, after)
	if err != nil {
		t.Fatalf("FormatPlanEntryChange: %v", err)
	}
	if !strings.Contains(got, "+ on_deploy: ROTATE") {
		t.Fatalf("expected rotate on_deploy line, got %q", got)
	}
}

func TestFormatPlanEntryChange_OnDeployScalarChange(t *testing.T) {
	before := plan.Key{
		Component: plan.Component{
			Name:     "api",
			ID:       "key-test0001",
			OnDeploy: common.ActionUpdate,
		},
		EndpointID: "ept-test0001",
	}
	after := before
	after.OnDeploy = common.ActionRotate

	plain := styles.New(false)
	got, err := FormatPlanEntryChange(plain, before, after)
	if err != nil {
		t.Fatalf("FormatPlanEntryChange: %v", err)
	}
	if !strings.Contains(got, "~ on_deploy: UPDATE -> ROTATE") {
		t.Fatalf("expected on_deploy scalar change, got %q", got)
	}
}

func TestFormatPlanEntryChange_EstimatedWeightBytes(t *testing.T) {
	created := time.Date(2026, 10, 4, 20, 25, 31, 0, time.UTC)
	before := plan.Model{
		Component: plan.Component{ID: "mdl-test0001", Name: "m"},
		Ref:       "org/model",
		Resolved: &plan.ModelResolution{
			Source: common.ModelSource{
				Type: common.ModelSourceTypeHuggingFace,
				HuggingFace: &common.ModelSourceHuggingFace{
					RepoID:           "org/model",
					Revision:         "aaaa",
					UsedStorageBytes: 100,
				},
			},
			ResolvedAt: created,
		},
	}
	after := before
	after.Resolved = &plan.ModelResolution{
		Source: common.ModelSource{
			Type: common.ModelSourceTypeHuggingFace,
			HuggingFace: &common.ModelSourceHuggingFace{
				RepoID:               "org/model",
				Revision:             "bbbb",
				UsedStorageBytes:     200,
				EstimatedWeightBytes: 5675987200,
			},
		},
		ResolvedAt: created,
	}

	plain := styles.New(false)
	got, err := FormatPlanEntryChange(plain, before, after)
	if err != nil {
		t.Fatalf("FormatPlanEntryChange: %v", err)
	}
	if !strings.Contains(got, "estimated_weight_bytes") {
		t.Fatalf("expected estimated_weight_bytes in diff, got %q", got)
	}
}

func TestFormatPlanEntryChange_NestedScalarRevision(t *testing.T) {
	created := time.Date(2026, 10, 4, 20, 25, 31, 0, time.UTC)
	before := plan.Model{
		Component: plan.Component{
			Name: "m",
			ID:   "mdl-test0001",
			Meta: common.ComponentMeta{CreatedAt: created},
		},
		Ref: "org/model",
		Resolved: &plan.ModelResolution{
			Source: common.ModelSource{
				Type: common.ModelSourceTypeHuggingFace,
				HuggingFace: &common.ModelSourceHuggingFace{
					RepoID:   "org/model",
					Revision: "aaaa",
				},
			},
			ResolvedAt: created,
		},
	}
	after := before
	after.Resolved = &plan.ModelResolution{
		Source: common.ModelSource{
			Type: common.ModelSourceTypeHuggingFace,
			HuggingFace: &common.ModelSourceHuggingFace{
				RepoID:   "org/model",
				Revision: "bbbb",
			},
		},
		ResolvedAt: created,
	}

	plain := styles.New(false)
	got, err := FormatPlanEntryChange(plain, before, after)
	if err != nil {
		t.Fatalf("FormatPlanEntryChange: %v", err)
	}
	if !strings.Contains(got, "revision: aaaa -> bbbb") {
		t.Fatalf("expected nested revision change, got %q", got)
	}
	if !strings.Contains(got, "~") {
		t.Fatalf("expected ~ marker for revision change, got %q", got)
	}
}

func TestFormatPlanEntryChange_KeepsContextAfterDeletingField(t *testing.T) {
	before := plan.Endpoint{Component: plan.Component{Name: "public", ID: "ept-test", Desc: "old description"}, ServiceID: "srv-test"}
	after := before
	after.Desc = ""
	got, err := FormatPlanEntryChange(styles.New(false), before, after)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(got, "- description: old description\n  meta:\n") {
		t.Fatalf("want removed description followed by unchanged metadata header:\n%s", got)
	}
}

func TestDiffYAMLLines_RepeatedKeysStayInTheirOwnSections(t *testing.T) {
	before := "first:\n  keep: 1\n  enabled: true\nsecond:\n  keep: 2\n"
	after := "first:\n  keep: 1\nsecond:\n  keep: 2\n  enabled: true\n"
	got := formatPlanEntryYAMLDiff(styles.New(false), PlanEntryDiffOptions{}, []byte(before), []byte(after))
	want := "  first:\n    keep: 1\n-   enabled: true\n  second:\n    keep: 2\n+   enabled: true\n"
	if got != want {
		t.Fatalf("want %q, got:\n%s", want, got)
	}
}

func TestDiffYAMLLines_NetworkEdgeCreateOnDeployBeforeEnabled(t *testing.T) {
	before := []string{
		"network:",
		"  edge:",
		"    enabled: false",
		"    waf:",
		"      enabled: false",
	}
	after := []string{
		"network:",
		"  edge:",
		"    on_deploy: CREATE",
		"    enabled: true",
		"    waf:",
		"      enabled: false",
	}
	out := diffYAMLLines(before, after)
	var edgeScalars []planLineDiff
	for _, chunk := range out {
		if chunk.kind == planDiffEqual {
			continue
		}
		if !strings.HasPrefix(chunk.after, "    ") || strings.HasPrefix(chunk.after, "      ") {
			continue
		}
		edgeScalars = append(edgeScalars, chunk)
	}
	if len(edgeScalars) != 2 {
		t.Fatalf("expected two edge scalar changes, got %d: %+v", len(edgeScalars), edgeScalars)
	}
	if edgeScalars[0].kind != planDiffAdd || edgeScalars[0].after != "    on_deploy: CREATE" {
		t.Fatalf("first edge change = %+v, want on_deploy CREATE", edgeScalars[0])
	}
	if edgeScalars[1].kind != planDiffChange {
		t.Fatalf("second edge change = %+v, want enabled change", edgeScalars[1])
	}
}

func TestFormatPlanEntryChange_NetworkEdgeAddMatchesPlanFieldOrder(t *testing.T) {
	enabled := true
	before := planpreview.NetworkEntry(plan.Network{
		Foundation: plan.NetworkFoundation{Enabled: &enabled, Cidr: "10.77.0.0/16", ZoneCount: 2},
		Edge:       plan.NormalizeNetworkEdge(plan.NetworkEdge{Enabled: false}),
	})
	after := planpreview.NetworkEntry(plan.Network{
		Foundation: plan.NetworkFoundation{Enabled: &enabled, Cidr: "10.77.0.0/16", ZoneCount: 2},
		Edge: plan.NormalizeNetworkEdge(plan.NetworkEdge{
			OnDeploy: common.ActionCreate,
			Enabled:  true,
		}),
	})
	got, err := FormatPlanEntryChange(styles.New(false), before, after)
	if err != nil {
		t.Fatalf("FormatPlanEntryChange: %v", err)
	}
	onDeployPos := strings.Index(got, "on_deploy: CREATE")
	enabledChangePos := strings.Index(got, "enabled: false -> true")
	if onDeployPos < 0 || enabledChangePos < 0 {
		t.Fatalf("expected on_deploy and enabled change lines, got:\n%s", got)
	}
	if onDeployPos > enabledChangePos {
		t.Fatalf("on_deploy should appear before enabled change:\n%s", got)
	}
}

func TestPlanDiffMarker_Alignment(t *testing.T) {
	plain := styles.New(false)
	if got := planDiffMarker(plain, '+'); got != "+ " {
		t.Fatalf("+ marker = %q, want \"+ \"", got)
	}
	if got := planDiffMarker(plain, ' '); got != "  " {
		t.Fatalf("context marker = %q, want two spaces", got)
	}
	addLine := formatPlanDiffAddedLine(plain, "name: x")
	contextLine := planDiffMarker(plain, ' ') + "name: x"
	if len([]rune(addLine)) != len([]rune(contextLine)) {
		t.Fatalf("marker width mismatch: add %q vs context %q", addLine, contextLine)
	}
}

func TestPresentSuccessPlanEntryChange_Spacing(t *testing.T) {
	var buf strings.Builder
	cp := NewConsolePresenter()
	cp.stdout = &buf

	prior := "Resolving model x…\n"
	_, _ = buf.WriteString(prior)

	msg := SuccessMessage("OK", "Title", "Model tinyll4 deleted from lvx-plan.yaml")
	entry := plan.Model{Component: plan.Component{Name: "tinyll4", ID: "mdl-test0001", OnDeploy: common.ActionCreate}}

	PresentSuccessPlanEntryChange(cp, msg, entry, nil)

	got := buf.String()
	if strings.HasPrefix(got, prior+"\n") {
		t.Fatalf("unexpected blank line before success message:\n%q", got)
	}
	if !strings.Contains(got, prior+"[✓] Model tinyll4 deleted from lvx-plan.yaml\n\n- name:") {
		t.Fatalf("expected blank line between success and diff, got:\n%q", got)
	}
}

func TestPlanEntryChangeFollowUpMessage_Spacing(t *testing.T) {
	var buf strings.Builder
	cp := NewConsolePresenter()
	cp.stdout = &buf
	cp.DisableColors()

	before := plan.Service{
		Component: plan.Component{Name: "api", ID: "srv-test0001"},
		Scaling:   plan.ServiceScaling{MinInstances: 1, MaxInstances: 1},
	}
	after := before
	after.Scaling.MinInstances = 0
	after.Scaling.MaxInstances = 0

	msg := SuccessMessage("OK", "Title", "Service api updated in lvx-plan.yaml")
	PresentSuccessPlanEntryChange(cp, msg, before, after)
	hint := InfoMessage("HINT", "Title", "Next deploy will terminate running instances")
	_ = cp.Message(hint)

	got := buf.String()
	marker := "Next deploy will terminate running instances"
	idx := strings.Index(got, marker)
	if idx < 2 || got[idx-1] != '\n' || got[idx-2] != '\n' {
		t.Fatalf("expected blank line between diff and follow-up message, got:\n%q", got)
	}
}

func TestPresentPlanEntryChange_NoLeadingNewline(t *testing.T) {
	var buf strings.Builder
	cp := NewConsolePresenter()
	cp.stdout = &buf
	cp.DisableColors()

	before := plan.Service{
		Component: plan.Component{Name: "api", ID: "srv-test0001"},
	}
	after := before
	after.OnDeploy = common.ActionDelete

	PresentPlanEntryChange(cp, before, after)

	got := buf.String()
	if strings.HasPrefix(got, "\n") {
		t.Fatalf("plan diff must not lead with newline: %q", got)
	}
	_ = cp.Write("next\n")
	if after := buf.String(); !strings.HasSuffix(after, "max_instances: 0\n\nnext\n") {
		t.Fatalf("output after the diff block should be separated by one blank row: %q", after)
	}
}

func TestDiffHasChanges(t *testing.T) {
	entry := plan.Model{
		Component: plan.Component{Name: "tinyll4", ID: "mdl-test0001", OnDeploy: common.ActionCreate},
		Ref:       "TinyLlama/TinyLlama-1.1B-Chat-v1.0",
	}
	plain := styles.New(false)
	addDiff, err := FormatPlanEntryChange(plain, nil, entry)
	if err != nil {
		t.Fatalf("FormatPlanEntryChange: %v", err)
	}
	if !DiffHasChanges(addDiff) {
		t.Fatalf("add diff should have changes: %q", addDiff)
	}

	same, err := FormatPlanEntryChange(plain, entry, entry)
	if err != nil {
		t.Fatalf("FormatPlanEntryChange same: %v", err)
	}
	if DiffHasChanges(same) {
		t.Fatalf("identical entries should be context-only: %q", same)
	}

	if DiffHasChanges("") || DiffHasChanges("   \n  ") {
		t.Fatal("empty diff should not have changes")
	}

	colored, err := FormatPlanEntryChange(styles.New(true), nil, entry)
	if err != nil {
		t.Fatalf("FormatPlanEntryChange colored: %v", err)
	}
	if styles.New(true).Enabled() && !DiffHasChanges(colored) {
		t.Fatalf("colored add diff should have changes: %q", colored)
	}

	list := map[string][]string{"subnets": {"subnet-a", "subnet-b"}}
	sameList, err := FormatPlanEntryChange(plain, list, list)
	if err != nil {
		t.Fatal(err)
	}
	if DiffHasChanges(sameList) {
		t.Fatalf("unchanged YAML list items should be context-only: %q", sameList)
	}
}
