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
	purgecore "lvx-deploy/internal/purge"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"lvx-deploy/internal/clioutput/styles"
)

type pruneFake struct {
	inventory purgecore.Inventory
	deleted   int
	pending   bool
}

type approvalFake struct {
	*pruneFake
	bound bool
	fail  bool
}

type failingDeleteFake struct{ *pruneFake }

type unexpectedInput struct{ t *testing.T }

func (r unexpectedInput) Read([]byte) (int, error) {
	r.t.Fatal("--yes must not read confirmation input")
	return 0, io.EOF
}

func executeTestPurge(home string, ctx context.Context, in io.Reader, out io.Writer, o purgeOptions, scope purgecore.Scope, backend purgecore.Backend) error {
	create := func(project string) (*os.File, string, error) {
		return createPurgeReportWithHome(project, func() (string, error) { return home, nil })
	}
	return executePurgeWithReport(ctx, in, out, o, scope, backend, create)
}

func (f *failingDeleteFake) Delete(context.Context, purgecore.Scope, purgecore.Resource) (bool, error) {
	f.deleted++
	return false, errors.New("AWS deletion denied")
}

func (f *approvalFake) SetApprovedInventory(inventory purgecore.Inventory) error {
	f.bound = true
	if f.fail {
		return errors.New("binding rejected")
	}
	if !inventory.Complete {
		return errors.New("incomplete inventory")
	}
	return nil
}

func (f *pruneFake) Scan(context.Context, purgecore.Scope) (purgecore.Inventory, error) {
	out := f.inventory
	out.Resources = append([]purgecore.Resource(nil), f.inventory.Resources...)
	return out, nil
}
func (f *pruneFake) Delete(_ context.Context, _ purgecore.Scope, r purgecore.Resource) (bool, error) {
	f.deleted++
	if f.pending {
		return true, nil
	}
	for i, v := range f.inventory.Resources {
		if v.ID == r.ID && v.Type == r.Type {
			f.inventory.Resources = append(f.inventory.Resources[:i], f.inventory.Resources[i+1:]...)
			break
		}
	}
	return false, nil
}
func pruneFixture(t *testing.T) (purgeOptions, purgecore.Scope, *pruneFake, string) {
	t.Helper()
	scope := purgecore.Scope{AccountID: "123456789012", Region: "us-west-2", ProjectID: "prj-test1234"}
	o := purgeOptions{options: options{accountID: scope.AccountID, region: scope.Region, projectID: scope.ProjectID}}
	f := &pruneFake{inventory: purgecore.Inventory{Scope: scope, Complete: true, Resources: []purgecore.Resource{{Type: "ami", ID: "ami-1", Stage: 1, Verified: true}}}}
	return o, scope, f, t.TempDir()
}
func TestPruneRequiresExactConfirmationBeforeReportOrDeletion(t *testing.T) {
	o, scope, f, home := pruneFixture(t)
	var out bytes.Buffer
	err := executeTestPurge(home, context.Background(), strings.NewReader("yes\n"), &out, o, scope, f)
	if err == nil || f.deleted != 0 {
		t.Fatalf("expected refusal: %v", err)
	}
	if _, err := os.Stat(filepath.Join(home, ".lvx-deploy", "purge")); !os.IsNotExist(err) {
		t.Fatalf("report should not exist: %v", err)
	}
	for _, want := range []string{"LVX Deploy AWS Purge", "prj-test1234", "AWS us-west-2 (123456789012)", "Resources proposed for deletion", "ORDER", "RESOURCE TYPE", "RESOURCE ID", "ami-1", "Type prj-test1234"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("missing %q in delete review: %s", want, out.String())
		}
	}
}

func TestPurgeYesSkipsPromptAndDeletesReviewedResources(t *testing.T) {
	o, scope, f, home := pruneFixture(t)
	o.yes = true
	var out bytes.Buffer
	if err := executeTestPurge(home, context.Background(), unexpectedInput{t}, &out, o, scope, f); err != nil {
		t.Fatal(err)
	}
	if f.deleted != 1 || strings.Contains(out.String(), "Type "+scope.ProjectID) || !strings.Contains(out.String(), "Resources proposed for deletion") {
		t.Fatalf("unexpected confirmed purge: deleted=%d output=%s", f.deleted, out.String())
	}
}

func TestPruneReviewShowsUnclassifiedResources(t *testing.T) {
	var out bytes.Buffer
	i := purgecore.Inventory{Resources: []purgecore.Resource{{Type: "unclassified_bucket", ID: "bucket-1", Stage: 999}}}
	if err := writePurgeReview(&out, styles.New(false), i); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"unclassified", "unclassified_bucket", "bucket-1"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("missing %q in delete review: %s", want, out.String())
		}
	}
}

func TestPruneReviewSeparatesDeletionDetails(t *testing.T) {
	var out bytes.Buffer
	if err := writePurgeReview(&out, styles.New(false), purgecore.Inventory{}); err != nil {
		t.Fatal(err)
	}
	for _, line := range []string{
		"volumes.\nAuto Scaling groups",
		"terminated.\nLoad balancer deletion",
		"default listeners.\nIAM role deletion",
		"inline policies.\nProject security group",
		"revoked.\nBootstrap stack deletion",
		"and policies.\nReview ownership",
		"project is retired.\nResources without",
	} {
		if !strings.Contains(out.String(), line) {
			t.Errorf("missing line break at %q", line)
		}
	}
}
func TestPruneRejectsIncompleteInventory(t *testing.T) {
	o, scope, f, home := pruneFixture(t)
	o.yes = true
	f.inventory.Complete = false
	var out bytes.Buffer
	err := executeTestPurge(home, context.Background(), strings.NewReader(scope.ProjectID+"\n"), &out, o, scope, f)
	if err == nil || f.deleted != 0 || strings.Contains(out.String(), "Type ") {
		t.Fatalf("expected refusal before confirmation: %v", err)
	}
}
func TestPruneWritesReportAndRescans(t *testing.T) {
	o, scope, f, home := pruneFixture(t)
	var out bytes.Buffer
	if err := executeTestPurge(home, context.Background(), strings.NewReader(scope.ProjectID+"\n"), &out, o, scope, f); err != nil {
		t.Fatal(err)
	}
	reports, err := filepath.Glob(filepath.Join(home, ".lvx-deploy", "purge", "*.jsonl"))
	if err != nil || len(reports) != 1 {
		t.Fatalf("reports: %v %v", reports, err)
	}
	data, err := os.ReadFile(reports[0])
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range []string{"\"reviewed\"", "\"starting\"", "\"action_result\"", "\"result\""} {
		if !strings.Contains(string(data), s) {
			t.Errorf("missing report event %s", s)
		}
	}
	if f.deleted != 1 || !strings.Contains(out.String(), "No supported project resources remain") {
		t.Fatalf("unexpected result: %s", out.String())
	}
}
func TestPruneReportsPendingWithoutClaimingComplete(t *testing.T) {
	o, scope, f, home := pruneFixture(t)
	f.pending = true
	var out bytes.Buffer
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	err := executeTestPurge(home, ctx, strings.NewReader(scope.ProjectID+"\n"), &out, o, scope, f)
	if !errors.Is(err, context.DeadlineExceeded) || !strings.Contains(err.Error(), filepath.Join(home, ".lvx-deploy", "purge")) || !strings.Contains(out.String(), "Waiting for AWS") || !strings.Contains(out.String(), "Deletion pending") || strings.Contains(out.String(), "No supported project resources remain") {
		t.Fatalf("unexpected output: %s", out.String())
	}
}

func TestPurgeCreatesDefaultReportOnSuccess(t *testing.T) {
	o, scope, f, home := pruneFixture(t)
	create := func(project string) (*os.File, string, error) {
		return createPurgeReportWithHome(project, func() (string, error) { return home, nil })
	}
	var out bytes.Buffer
	if err := executePurgeWithReport(context.Background(), strings.NewReader(scope.ProjectID+"\n"), &out, o, scope, f, create); err != nil {
		t.Fatal(err)
	}
	files, err := filepath.Glob(filepath.Join(home, ".lvx-deploy", "purge", "*.jsonl"))
	if err != nil || len(files) != 1 || !strings.Contains(out.String(), files[0]) || f.deleted != 1 {
		t.Fatalf("default report missing: files=%v deleted=%d error=%v output=%s", files, f.deleted, err, out.String())
	}
}

func TestPruneBindsReviewedTargetsBeforeDeletion(t *testing.T) {
	o, scope, inner, home := pruneFixture(t)
	f := &approvalFake{pruneFake: inner}
	var out bytes.Buffer
	if err := executeTestPurge(home, context.Background(), strings.NewReader(scope.ProjectID+"\n"), &out, o, scope, f); err != nil || !f.bound || f.deleted != 1 {
		t.Fatalf("expected reviewed inventory binding before deletion: %v", err)
	}
}

func TestPruneStopsIfInventoryBindingFails(t *testing.T) {
	o, scope, inner, home := pruneFixture(t)
	f := &approvalFake{pruneFake: inner, fail: true}
	var out bytes.Buffer
	if err := executeTestPurge(home, context.Background(), strings.NewReader(scope.ProjectID+"\n"), &out, o, scope, f); err == nil || f.deleted != 0 {
		t.Fatalf("expected refusal before deletion: %v", err)
	}
	if _, err := os.Stat(filepath.Join(home, ".lvx-deploy", "purge")); !os.IsNotExist(err) {
		t.Fatalf("report should not exist: %v", err)
	}
}

func TestPurgeDefaultReportAndFailurePath(t *testing.T) {
	o, scope, inner, home := pruneFixture(t)
	create := func(project string) (*os.File, string, error) {
		return createPurgeReportWithHome(project, func() (string, error) { return home, nil })
	}
	var out bytes.Buffer
	err := executePurgeWithReport(context.Background(), strings.NewReader(scope.ProjectID+"\n"), &out, o, scope, &failingDeleteFake{inner}, create)
	if err == nil || !strings.Contains(err.Error(), "AWS deletion denied") {
		t.Fatalf("expected deletion error: %v", err)
	}
	files, globErr := filepath.Glob(filepath.Join(home, ".lvx-deploy", "purge", "*.jsonl"))
	if globErr != nil || len(files) != 1 || !strings.Contains(err.Error(), files[0]) || !strings.Contains(out.String(), files[0]) {
		t.Fatalf("report missing from error/output: files=%v error=%v output=%s", files, err, out.String())
	}
	data, readErr := os.ReadFile(files[0])
	if readErr != nil || !strings.Contains(string(data), `"event":"reviewed"`) || !strings.Contains(string(data), `"event":"result"`) {
		t.Fatalf("report missing events: %s %v", data, readErr)
	}
}

func TestPurgeReportCreationFailureStopsDeletion(t *testing.T) {
	o, scope, f, _ := pruneFixture(t)
	sentinel := errors.New("home unavailable")
	create := func(project string) (*os.File, string, error) {
		return createPurgeReportWithHome(project, func() (string, error) { return "", sentinel })
	}
	err := executePurgeWithReport(context.Background(), strings.NewReader(scope.ProjectID+"\n"), io.Discard, o, scope, f, create)
	if !errors.Is(err, sentinel) || f.deleted != 0 {
		t.Fatalf("expected report error before deletion: %v, deleted %d", err, f.deleted)
	}
}

func TestPurgeSkipsReportForEmptyOrDeclined(t *testing.T) {
	for _, empty := range []bool{true, false} {
		o, scope, f, _ := pruneFixture(t)
		if empty {
			f.inventory.Resources = nil
		}
		called := false
		create := func(string) (*os.File, string, error) {
			called = true
			return nil, "", errors.New("unexpected")
		}
		err := executePurgeWithReport(context.Background(), strings.NewReader("no\n"), io.Discard, o, scope, f, create)
		if called || f.deleted != 0 || (empty && err != nil) || (!empty && err == nil) {
			t.Fatalf("empty=%v called=%v deleted=%d err=%v", empty, called, f.deleted, err)
		}
	}
}
