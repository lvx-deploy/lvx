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

package deploycommand

import (
	"bytes"
	"strings"
	"testing"

	"lvx-deploy/internal/clioutput"
	"lvx-deploy/internal/defaults"
	"lvx-deploy/internal/ec2quota"
	"lvx-deploy/internal/plan"
	"lvx-deploy/internal/planner"
	"lvx-deploy/internal/types"
)

func TestDeployPlanPreviewWithQuotaActivity(t *testing.T) {
	var stdout, stderr bytes.Buffer
	cp := clioutput.NewTestConsolePresenter(&stdout, &stderr)
	formatter := plan.NewFormatterFromExecutionPlan(
		deployPreviewExecPlan(),
		defaults.PlanFileName,
		defaults.StateFileName,
		false,
	).WithHideDeployHint().WithProductOnlyHeader().WithEntryDiffs(true).WithStyles(cp.Styles())

	full := formatter.Format()
	header := formatter.Header()
	body := strings.TrimPrefix(full, header+"\n\n")
	if body == full {
		t.Fatalf("plan body did not follow the header:\n%s", full)
	}

	var notes []string
	err := writeDeployPlanPreview(cp, formatter, true, nil, func(note func(string)) []ec2quota.FamilyResult {
		clioutput.NoteQuotaFetches(func(line string) {
			note(line)
			notes = append(notes, line)
		}, "us-west-1")
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}

	want := header + "\n\n" + strings.Join(notes, "\n") + "\n\n" + body
	if got := stdout.String(); got != want {
		t.Fatalf("got %q\nwant %q", got, want)
	}
	if strings.Count(stdout.String(), "LVX Deploy\n") != 1 && strings.Count(stdout.String(), "LVX Deploy") != 1 {
		t.Fatalf("duplicate product header:\n%s", stdout.String())
	}
	if strings.Contains(stdout.String(), "Resolving AWS credentials") {
		t.Fatalf("deploy preview should not re-resolve credentials:\n%s", stdout.String())
	}
}

func deployPreviewExecPlan() *planner.ExecutionPlan {
	return &planner.ExecutionPlan{
		Diff: &planner.DiffResult{
			Plan:  &types.Project{ID: "prj-test", Name: "demo"},
			State: &types.Project{ID: "prj-test"},
		},
	}
}
