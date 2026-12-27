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
	"bytes"
	"strings"
	"testing"
)

func TestNoteQuotaFetchesAnnouncesBothReads(t *testing.T) {
	var lines []string
	NoteQuotaFetches(func(line string) { lines = append(lines, line) }, "us-west-1")
	want := []string{
		QuotaFetchLine("us-west-1"),
		QuotaUsageLine("us-west-1"),
	}
	if strings.Join(lines, "\n") != strings.Join(want, "\n") {
		t.Fatalf("lines = %q, want %q", lines, want)
	}
}

func TestCompactPageWithActivitySpacing(t *testing.T) {
	var stdout, stderr bytes.Buffer
	cp := NewTestConsolePresenter(&stdout, &stderr)
	header := "LVX Deploy Plan\ndemo (prj-test)"
	body := "Order of Operations\n\nNo operations to perform\n\nResult: NO CHANGES (0 operations)\n"

	notes := []string{ResolvingAWSCredentialsLine(), QuotaFetchLine("us-west-1"), QuotaUsageLine("us-west-1")}
	page := NewCompactPage(cp)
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
	if strings.Contains(stdout.String(), "\n\n\n") {
		t.Fatalf("stacked blank lines:\n%s", stdout.String())
	}
}

func TestCompactPageWithoutActivityMatchesHeaderPlusBody(t *testing.T) {
	var stdout, stderr bytes.Buffer
	cp := NewTestConsolePresenter(&stdout, &stderr)
	header := "LVX Deploy Audit\ndemo (prj-test)"
	body := "Orphaned Resources\n\nResult: CLEAN (0 orphans)\n"
	full := header + "\n\n" + body

	page := NewCompactPage(cp)
	if err := page.Start(header); err != nil {
		t.Fatal(err)
	}
	if err := page.Finish(body); err != nil {
		t.Fatal(err)
	}
	if got := stdout.String(); got != full {
		t.Fatalf("got %q\nwant %q", got, full)
	}
}
