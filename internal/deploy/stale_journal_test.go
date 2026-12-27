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

package deploy

import (
	"testing"

	"lvx-deploy/internal/types"
	"lvx-deploy/internal/types/state"
)

func TestDiffStaleJournal(t *testing.T) {
	before := map[string]state.AWSDeployResource{
		types.ResourceKeyNATEIPAt(0): {ID: "eipalloc-stale"},
		types.ResourceKeyVPC:         {ID: "vpc-good"},
	}
	after := map[string]state.AWSDeployResource{
		types.ResourceKeyVPC: {ID: "vpc-good"},
	}

	entries := DiffStaleJournal(before, after, "network", "prj-1", "network")
	if len(entries) != 1 {
		t.Fatalf("entries = %d, want 1", len(entries))
	}
	if entries[0].ResourceKey != types.ResourceKeyNATEIPAt(0) {
		t.Fatalf("resource key = %q", entries[0].ResourceKey)
	}
	if entries[0].ResourceRef != "eipalloc-stale" {
		t.Fatalf("resource ref = %q", entries[0].ResourceRef)
	}
}

func TestResourceRefDisplay(t *testing.T) {
	if got := ResourceRefDisplay(state.AWSDeployResource{ARN: "arn:1", ID: "id-1"}); got != "arn:1" {
		t.Fatalf("got %q", got)
	}
	if got := ResourceRefDisplay(state.AWSDeployResource{Name: "asg-name"}); got != "asg-name" {
		t.Fatalf("got %q", got)
	}
}

func TestJournalHasResources(t *testing.T) {
	if journalHasResources(&state.AWSDeployJournal{Resources: map[string]state.AWSDeployResource{}}) {
		t.Fatal("expected empty resources to be false")
	}
	if !journalHasResources(&state.AWSDeployJournal{
		Resources: map[string]state.AWSDeployResource{types.ResourceKeyVPC: {ID: "vpc-1"}},
	}) {
		t.Fatal("expected non-empty journal")
	}
}
