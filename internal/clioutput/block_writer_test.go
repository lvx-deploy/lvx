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

	"lvx-deploy/internal/types/common"
	plantypes "lvx-deploy/internal/types/plan"
)

func TestBlockWriter_GapByPriorEnding(t *testing.T) {
	cases := []struct {
		name  string
		prior string
		want  string
	}{
		{"no prior output", "", "next\n"},
		{"mid-line", "prompt: ", "prompt: \n\nnext\n"},
		{"one newline", "line\n", "line\n\nnext\n"},
		{"blank row", "line\n\n", "line\n\nnext\n"},
		{"stacked blank rows", "line\n\n\n", "line\n\n\nnext\n"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var buf bytes.Buffer
			bw := NewBlockWriter(&buf)
			_, _ = bw.Write([]byte(tc.prior))
			if err := bw.Block("next"); err != nil {
				t.Fatal(err)
			}
			if got := buf.String(); got != tc.want {
				t.Fatalf("got %q, want %q", got, tc.want)
			}
		})
	}
}

func TestBlockWriter_ConsecutiveBlocks(t *testing.T) {
	var buf bytes.Buffer
	bw := NewBlockWriter(&buf)
	_ = bw.Block("first\nstill first")
	_ = bw.Block("second")
	_ = bw.Block("third")
	want := "first\nstill first\n\nsecond\n\nthird\n"
	if got := buf.String(); got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestBlockWriter_IgnoresNewlinesAroundText(t *testing.T) {
	var buf bytes.Buffer
	bw := NewBlockWriter(&buf)
	_ = bw.Block("\n\nfirst\n\n\n")
	_ = bw.Block("\nsecond\n")
	want := "first\n\nsecond\n"
	if got := buf.String(); got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestBlockWriter_KeepsIndentation(t *testing.T) {
	var buf bytes.Buffer
	bw := NewBlockWriter(&buf)
	_ = bw.Block("  docker_hub:\n~   username: x")
	if got := buf.String(); got != "  docker_hub:\n~   username: x\n" {
		t.Fatalf("leading spaces must be preserved, got %q", got)
	}
}

func TestBlockWriter_EmptyBlockWritesNothing(t *testing.T) {
	var buf bytes.Buffer
	bw := NewBlockWriter(&buf)
	_, _ = bw.Write([]byte("line\n"))
	_ = bw.Block("")
	_ = bw.Block("\n\n")
	if got := buf.String(); got != "line\n" {
		t.Fatalf("empty block should be a no-op, got %q", got)
	}
}

func TestBlockWriter_WritePassesThroughUnchanged(t *testing.T) {
	var buf bytes.Buffer
	bw := NewBlockWriter(&buf)
	chunks := []string{"a", "\n", "", "\n\n", "b\nc", "\n"}
	for _, c := range chunks {
		n, err := bw.Write([]byte(c))
		if err != nil || n != len(c) {
			t.Fatalf("Write(%q) = %d, %v", c, n, err)
		}
	}
	if got := buf.String(); got != strings.Join(chunks, "") {
		t.Fatalf("Write must not alter bytes, got %q", got)
	}
}

func TestBlockWriter_NewlinesAcrossWrites(t *testing.T) {
	var buf bytes.Buffer
	bw := NewBlockWriter(&buf)
	_, _ = bw.Write([]byte("line"))
	_, _ = bw.Write([]byte("\n"))
	_, _ = bw.Write([]byte("\n"))
	_ = bw.Block("next")
	if got := buf.String(); got != "line\n\nnext\n" {
		t.Fatalf("newlines split across writes should count together, got %q", got)
	}
}

func TestBlockWriter_EchoedNewline(t *testing.T) {
	var buf bytes.Buffer
	bw := NewBlockWriter(&buf)
	_, _ = bw.Write([]byte("Continue? [y/N]: "))
	bw.EchoedNewline()
	_ = bw.Block("next")
	if got := buf.String(); got != "Continue? [y/N]: \nnext\n" {
		t.Fatalf("echoed Enter counts as one newline, got %q", got)
	}
}

func TestBlockWriter_WriteAfterBlockIsSeparated(t *testing.T) {
	cases := []struct {
		name  string
		after []string
		want  string
	}{
		{"visible line", []string{"line\n"}, "block\n\nline\n"},
		{"gap already completed", []string{"\n", "line\n"}, "block\n\nline\n"},
		{"leading newline in write", []string{"\nline\n"}, "block\n\nline\n"},
		{"two lines stay together", []string{"one\n", "two\n"}, "block\n\none\ntwo\n"},
		{"prompt without newline", []string{"Continue? "}, "block\n\nContinue? "},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var buf bytes.Buffer
			bw := NewBlockWriter(&buf)
			_ = bw.Block("block")
			for _, w := range tc.after {
				_, _ = bw.Write([]byte(w))
			}
			if got := buf.String(); got != tc.want {
				t.Fatalf("got %q, want %q", got, tc.want)
			}
		})
	}
}

func TestBlockWriter_UntrackedOverlay(t *testing.T) {
	var buf bytes.Buffer
	bw := NewBlockWriter(&buf)
	_, _ = bw.Write([]byte("content\n"))
	overlay := bw.Untracked()
	_, _ = overlay.Write([]byte("\nfooter\n"))
	_, _ = overlay.Write([]byte("\x1b[2A\x1b[J"))
	_ = bw.Block("next")
	want := "content\n\nfooter\n\x1b[2A\x1b[J\nnext\n"
	if got := buf.String(); got != want {
		t.Fatalf("overlay writes must not change the record\n got %q\nwant %q", got, want)
	}
}

func TestBlockWriter_SiblingSharesRecord(t *testing.T) {
	var screen bytes.Buffer
	stdout := NewBlockWriter(&screen)
	stderr := stdout.Sibling(&screen)
	_, _ = stdout.Write([]byte("out\n"))
	_, _ = stderr.Write([]byte("err\n\n"))
	_ = stdout.Block("next")
	if got := screen.String(); got != "out\nerr\n\nnext\n" {
		t.Fatalf("stdout should see stderr's trailing blank row, got %q", got)
	}
}

// TestSessionBlock_AfterLayerOutput checks Block against every way the output layer can
// currently end a block: whatever came before, exactly one blank row precedes the block.
func TestSessionBlock_AfterLayerOutput(t *testing.T) {
	entry := plantypes.Model{Component: plantypes.Component{Name: "m", ID: "mdl-test0001", OnDeploy: common.ActionCreate}}
	cases := []struct {
		name  string
		prior func(cp *ConsolePresenter)
	}{
		{"nothing", func(*ConsolePresenter) {}},
		{"Message", func(cp *ConsolePresenter) {
			_ = cp.Message(SuccessMessage("OK", "Title", "Model m added"))
		}},
		{"multi-line warning Message", func(cp *ConsolePresenter) {
			_ = cp.Message(DefaultMessageRegistry.Get(InfoCredentialEnvHint, "TOKEN", "TOKEN", "<token>"))
		}},
		{"PresentSuccessPlanEntryChange", func(cp *ConsolePresenter) {
			PresentSuccessPlanEntryChange(cp, SuccessMessage("OK", "Title", "Model m added"), nil, entry)
		}},
		{"PresentPlanNextSteps", func(cp *ConsolePresenter) {
			PresentPlanNextSteps(cp)
		}},
		{"stream line", func(cp *ConsolePresenter) {
			_ = NewStreamWriterFromSession(cp).WriteLine("12:00:00  Creating stack…")
		}},
		{"stream Block", func(cp *ConsolePresenter) {
			_ = NewStreamWriterFromSession(cp).Block("Bootstrap")
		}},
		{"Document with Result", func(cp *ConsolePresenter) {
			doc := NewDocument(cp.Styles())
			doc.Section("Summary", "body")
			doc.Result(SuccessLine(cp.Styles(), "READY"), "")
			_ = cp.Write(doc.String())
		}},
		{"Document with ResultTerminal", func(cp *ConsolePresenter) {
			doc := NewDocument(cp.Styles())
			doc.Section("Summary", "body")
			doc.ResultTerminal(SuccessLine(cp.Styles(), "READY"), "")
			_ = cp.Write(doc.String())
		}},
		{"Write without newline", func(cp *ConsolePresenter) {
			_ = cp.Write("Continue? [y/N]: ")
		}},
		{"stderr Warn", func(cp *ConsolePresenter) {
			_ = cp.Warn("careful")
		}},
		{"Block", func(cp *ConsolePresenter) {
			_ = cp.Block("earlier block")
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var screen bytes.Buffer
			cp := NewTestConsolePresenter(&screen, &screen)
			tc.prior(cp)
			priorLen := screen.Len()
			if err := cp.Block("next block"); err != nil {
				t.Fatal(err)
			}
			got := screen.String()
			if !strings.HasSuffix(got, "next block\n") {
				t.Fatalf("block must end with one newline, got %q", got)
			}
			before := strings.TrimSuffix(got, "next block\n")
			if priorLen == 0 {
				if before != "" {
					t.Fatalf("first block must not lead with a blank row, got %q", got)
				}
				return
			}
			if !strings.HasSuffix(before, "\n\n") || strings.HasSuffix(before, "\n\n\n") {
				t.Fatalf("want exactly one blank row before the block, got %q", got)
			}
			if !strings.HasPrefix(got, before[:priorLen]) {
				t.Fatalf("Block must not rewrite prior output, got %q", got)
			}
		})
	}
}

func TestSessionBlock_WrapsSwappedStdout(t *testing.T) {
	var buf strings.Builder
	cp := NewConsolePresenter()
	cp.stdout = &buf
	_ = cp.Write("line\n")
	_ = cp.Block("next")
	if got := buf.String(); got != "line\n\nnext\n" {
		t.Fatalf("output written before Block must still be tracked, got %q", got)
	}
}

func TestBlockWriter_Prompt(t *testing.T) {
	cases := []struct {
		name   string
		before string
		echoed bool
		want   string
	}{
		{"after line, echoed answer", "line\n", true, "line\n\nOK? \n\nnext\n"},
		{"after line, piped answer", "line\n", false, "line\n\nOK? \n\nnext\n"},
		{"first output, echoed answer", "", true, "OK? \n\nnext\n"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var buf bytes.Buffer
			bw := NewBlockWriter(&buf)
			_, _ = bw.Write([]byte(tc.before))
			_ = bw.Prompt("OK? ")
			if tc.echoed {
				bw.EchoedNewline()
				buf.WriteString("\n") // what the terminal shows
			}
			_, _ = bw.Write([]byte("next\n"))
			if got := buf.String(); got != tc.want {
				t.Fatalf("got %q, want %q", got, tc.want)
			}
		})
	}
}
