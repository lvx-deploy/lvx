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

package purge

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"lvx-deploy/internal/clioutput/styles"
)

func TestPurgeCommandDryRunUsesExplicitScope(t *testing.T) {
	dir := t.TempDir()
	previous, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chdir(previous) })
	previewCalls, deleteCalls := 0, 0
	preview := func(_ context.Context, _ io.Writer, o options) error {
		previewCalls++
		if o.projectID != "prj-test1234" || o.accountID != "123456789012" || o.region != "us-west-2" || o.profile != "operator" {
			t.Fatalf("wrong explicit scope: %+v", o)
		}
		return nil
	}
	execute := func(context.Context, io.Reader, io.Writer, purgeOptions) error { deleteCalls++; return nil }
	for _, withLocalProject := range []bool{false, true} {
		if withLocalProject {
			if err := os.WriteFile(filepath.Join(dir, "lvx-plan.yaml"), []byte("id: prj-different\n"), 0600); err != nil {
				t.Fatal(err)
			}
		}
		cmd := newCommand(preview, execute)
		cmd.SetOut(io.Discard)
		cmd.SetArgs([]string{"--dry-run", "--project-id", "prj-test1234", "--account-id", "123456789012", "--region", "us-west-2", "--aws-profile", "operator"})
		if err := cmd.Execute(); err != nil {
			t.Fatal(err)
		}
	}
	if previewCalls != 2 || deleteCalls != 0 {
		t.Fatalf("preview=%d delete=%d", previewCalls, deleteCalls)
	}
	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) != 1 || entries[0].Name() != "lvx-plan.yaml" {
		t.Fatalf("unexpected files after preview: %v %v", entries, err)
	}
}

func TestPurgeCommandRejectsInvalidFlagsBeforeExecution(t *testing.T) {
	for _, args := range [][]string{
		{"--dry-run", "--yes"},
		{"--dry-run", "-y"},
		{"--yes"},
		{"--confirm-project", "prj-test1234"},
		{"--report", "report.jsonl"},
		{"--dry-run", "--project-id", "prj-test1234"},
	} {
		called := false
		cmd := newCommand(func(context.Context, io.Writer, options) error { called = true; return nil }, func(context.Context, io.Reader, io.Writer, purgeOptions) error {
			called = true
			return errors.New("unexpected")
		})
		cmd.SilenceErrors, cmd.SilenceUsage = true, true
		cmd.SetArgs(args)
		if err := cmd.Execute(); err == nil || called {
			t.Fatalf("args %v: err=%v called=%v", args, err, called)
		}
	}
}

func TestPurgeCommandAcceptsYesAndShorthand(t *testing.T) {
	for _, flag := range []string{"--yes", "-y"} {
		called := false
		cmd := newCommand(func(context.Context, io.Writer, options) error {
			t.Fatal("unexpected preview")
			return nil
		}, func(_ context.Context, _ io.Reader, _ io.Writer, o purgeOptions) error {
			called = true
			if !o.yes || o.projectID != "prj-test1234" || o.accountID != "123456789012" || o.region != "us-west-2" {
				t.Fatalf("confirmation or scope lost: %+v", o)
			}
			return nil
		})
		cmd.SetArgs([]string{flag, "--project-id", "prj-test1234", "--account-id", "123456789012", "--region", "us-west-2"})
		if err := cmd.Execute(); err != nil || !called {
			t.Fatalf("%s not dispatched: called=%v err=%v", flag, called, err)
		}
	}
}

func TestValidate(t *testing.T) {
	good := options{projectID: "prj-htd6bevg", region: "us-west-2", accountID: "123456789012"}
	if err := good.validate(); err != nil {
		t.Fatal(err)
	}
	for _, o := range []options{
		{projectID: "prj-", region: good.region, accountID: good.accountID},
		{projectID: "prj-htd6bevg/other", region: good.region, accountID: good.accountID},
		{projectID: good.projectID, region: good.region, accountID: "123"},
		{projectID: good.projectID, accountID: good.accountID},
	} {
		if err := o.validate(); err == nil {
			t.Fatalf("expected invalid input: %+v", o)
		}
	}
}

func TestReportDoesNotClaimEmptyInventoryIsClean(t *testing.T) {
	var out bytes.Buffer
	sty := styles.New(false)
	if err := writePurgeHeader(&out, sty, "AWS Purge Preview", options{projectID: "prj-htd6bevg", accountID: "123456789012", region: "us-west-2"}); err != nil {
		t.Fatal(err)
	}
	err := writeCandidatePlan(&out, sty, options{projectID: "prj-htd6bevg", accountID: "123456789012", region: "us-west-2"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	text := out.String()
	for _, want := range []string{"LVX Deploy AWS Purge Preview", "prj-htd6bevg", "AWS us-west-2 (123456789012)", "No candidates found by the checks performed", "cannot find every resource", "No resources were deleted"} {
		if !strings.Contains(text, want) {
			t.Fatalf("missing %q in %q", want, text)
		}
	}
}

func TestReportSortsFindings(t *testing.T) {
	var out bytes.Buffer
	err := writeCandidatePlan(&out, styles.New(false), options{}, map[string]struct{}{"vpc\tvpc-b": {}, "ami\tami-a": {}})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Index(out.String(), "vpc-b") < 0 || strings.Index(out.String(), "ami-a") < 0 || strings.Index(out.String(), "vpc-b") > strings.Index(out.String(), "ami-a") {
		t.Fatal("findings do not follow the deletion order")
	}
	for _, want := range []string{"ORDER", "RESOURCE TYPE", "RESOURCE ID", "│"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("table missing %q", want)
		}
	}
}

func TestReportEndsWithScopedDeleteCommand(t *testing.T) {
	var out bytes.Buffer
	o := options{projectID: "prj-htd6bevg", accountID: "123456789012", region: "us-west-2", profile: "team's admin"}
	if err := writeCandidatePlan(&out, styles.New(false), o, nil); err != nil {
		t.Fatal(err)
	}
	want := "aws purge --project-id prj-htd6bevg --account-id 123456789012 --region us-west-2 --aws-profile 'team'\\''s admin'` to review and confirm deletion."
	if !strings.HasSuffix(strings.TrimSpace(out.String()), want) {
		t.Fatalf("missing scoped, shell-safe final command: %s", out.String())
	}
	if strings.Index(out.String(), "No resources were deleted.") > strings.Index(out.String(), "aws purge") {
		t.Fatal("delete hint must follow the scan warning")
	}
}
