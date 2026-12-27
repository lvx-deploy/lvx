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
	"regexp"
	"sort"
	"strings"
	"testing"
)

var formatVerbRE = regexp.MustCompile(`%[sdv]`)

func TestCatalogMessagesSnapshotGolden(t *testing.T) {
	cp := NewConsolePresenter()
	cp.DisableColors()

	codes := make([]string, 0, len(initializeMessages()))
	for code := range initializeMessages() {
		codes = append(codes, code)
	}
	sort.Strings(codes)

	var b strings.Builder
	for i, code := range codes {
		if i > 0 {
			b.WriteString("---\n")
		}
		msg := DefaultMessageRegistry.Get(code, sampleMessageArgs(msgFromRegistry(code).Details)...)
		b.WriteString(strings.TrimSuffix(cp.formatMessage(msg), "\n"))
	}

	got := b.String() + "\n"
	AssertGolden(t, "catalog_messages_snapshot", got)
}

func msgFromRegistry(code string) Message {
	return initializeMessages()[code]
}

func sampleMessageArgs(details string) []any {
	n := len(formatVerbRE.FindAllString(details, -1))
	args := make([]any, n)
	for i := range args {
		args[i] = "…"
	}
	return args
}

func TestCatalogMessagesSnapshotCoversRegistry(t *testing.T) {
	msgs := initializeMessages()
	if len(msgs) == 0 {
		t.Fatal("expected catalog messages")
	}
	if _, ok := msgs[OKModelAdded]; !ok {
		t.Fatalf("registry missing %s", OKModelAdded)
	}
}

func TestCatalogHintLevelGlyph(t *testing.T) {
	cp := NewConsolePresenter()
	cp.DisableColors()

	for _, code := range []string{InfoServiceScalingDeployHint, InfoKeyRotateImmediateSwap} {
		var msg Message
		if code == InfoServiceScalingDeployHint {
			msg = DefaultMessageRegistry.Get(code, "New instance(s) launch")
		} else {
			msg = DefaultMessageRegistry.Get(code)
		}
		if msg.Level != LevelHint {
			t.Fatalf("%s: level = %v, want LevelHint", code, msg.Level)
		}
		out := cp.formatMessage(msg)
		if !strings.Contains(out, "(ℹ) ") {
			t.Fatalf("%s: expected hint glyph: %q", code, out)
		}
	}

	guidance := DefaultMessageRegistry.Get(InfoPlanReviewHint)
	if guidance.Level != LevelInfo {
		t.Fatalf("level = %v, want LevelInfo", guidance.Level)
	}
	plain := cp.formatMessage(guidance)
	if strings.Contains(plain, "(ℹ)") {
		t.Fatalf("plan review hint should stay plain info: %q", plain)
	}
}
