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

package cmd

import (
	"bytes"
	"errors"
	"strings"
	"testing"

	"lvx-deploy/internal/clioutput"
	"lvx-deploy/internal/cloudbootstrap"
	"lvx-deploy/internal/ec2quota"
	"lvx-deploy/internal/instance"
	"lvx-deploy/internal/plan"
	"lvx-deploy/internal/planner"
	"lvx-deploy/internal/types"
	plantypes "lvx-deploy/internal/types/plan"
)

func TestPlanCapacityWithoutSession(t *testing.T) {
	note := func(string) { t.Fatal("unexpected AWS quota read") }
	launch := &planner.ExecutionPlan{Diff: &planner.DiffResult{Images: planner.ImageDiff{ToBuild: []plantypes.Image{{}}}}}
	routing := &planner.ExecutionPlan{Diff: &planner.DiffResult{
		Endpoints: planner.EndpointDiff{ToUpdate: []types.Endpoint{{}}},
		Keys:      planner.KeyDiff{ToRotate: []types.Key{{}}},
	}}
	for _, tc := range []struct {
		exec *planner.ExecutionPlan
		err  error
		want string
	}{
		{launch, cloudbootstrap.ErrNotBootstrapped, "has not been bootstrapped"},
		{launch, errors.New("expired login"), "deploy role session could not be opened"},
		{routing, cloudbootstrap.ErrNotBootstrapped, ""},
	} {
		var report instance.ReconcileReport
		checkPlanCapacity(t.Context(), tc.exec, &types.Project{}, nil, tc.err, note, &report)
		notes := append(report.Infos, report.Warnings...)
		if tc.want == "" && len(notes) != 0 || tc.want != "" && (len(notes) != 1 || !strings.Contains(notes[0], tc.want)) {
			t.Errorf("notes = %v, want %q", notes, tc.want)
		}
	}
}

func TestWritePlanWithQuotaFetchShowsHeaderThenActivity(t *testing.T) {
	var stdout, stderr bytes.Buffer
	cp := clioutput.NewTestConsolePresenter(&stdout, &stderr)
	formatter := plan.NewFormatterFromExecutionPlan(demoExecPlan(), "lvx-plan.yaml", "lvx-state.yaml", false).WithStyles(cp.Styles())
	full := formatter.Format()
	header := formatter.Header()
	body := strings.TrimPrefix(full, header+"\n\n")
	if body == full {
		t.Fatalf("plan body did not follow the header:\n%s", full)
	}

	var notes []string
	err := plan.WriteWithQuotaFetch(clioutput.AsSession(cp), formatter, func(note func(string)) []ec2quota.FamilyResult {
		note(clioutput.ResolvingAWSCredentialsLine())
		notes = append(notes, clioutput.ResolvingAWSCredentialsLine())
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
	if strings.Count(stdout.String(), "LVX Deploy Plan") != 1 {
		t.Fatalf("header printed more than once:\n%s", stdout.String())
	}
}

func TestWritePlanWithQuotaFetchWithoutNotesMatchesPlan(t *testing.T) {
	var stdout, stderr bytes.Buffer
	cp := clioutput.NewTestConsolePresenter(&stdout, &stderr)
	formatter := plan.NewFormatterFromExecutionPlan(demoExecPlan(), "lvx-plan.yaml", "lvx-state.yaml", false).WithStyles(cp.Styles())
	full := formatter.Format()

	if err := plan.WriteWithQuotaFetch(clioutput.AsSession(cp), formatter, func(func(string)) []ec2quota.FamilyResult {
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if got := stdout.String(); got != full {
		t.Fatalf("got %q\nwant %q", got, full)
	}
}

func demoExecPlan() *planner.ExecutionPlan {
	return &planner.ExecutionPlan{
		Diff: &planner.DiffResult{
			Plan:  &types.Project{ID: "prj-test", Name: "demo"},
			State: &types.Project{ID: "prj-test"},
		},
	}
}
