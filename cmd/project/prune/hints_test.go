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

package prune

import (
	"testing"

	"lvx-deploy/internal/clioutput/styles"
	"lvx-deploy/internal/orphan"
)

func TestPruneSlowDeleteHints(t *testing.T) {
	if pruneHasSlowDeletes([]orphan.Record{{ResourceType: "auto_scaling_group"}}) {
		t.Fatal("ASG prune is fire-and-forget; should not be marked as a blocking slow delete")
	}
	if pruneHasSlowDeletes([]orphan.Record{{ResourceType: "listener_rule"}}) {
		t.Fatal("listener_rule should not be marked slow")
	}
	if !pruneHasSlowDeletes([]orphan.Record{{ResourceType: "nat_gateway"}}) {
		t.Fatal("expected NAT batch to be marked slow")
	}
	if got := pruneSlowDeleteSuffix("nat_gateway"); got == "" {
		t.Fatal("expected slow suffix for nat_gateway")
	}
	if got := pruneSlowDeleteSuffix("auto_scaling_group"); got != "" {
		t.Fatalf("unexpected suffix for auto_scaling_group: %q", got)
	}
	if got := pruneSlowDeleteSuffix("iam_role"); got != "" {
		t.Fatalf("unexpected suffix for iam_role: %q", got)
	}
}

func TestPruneNextStepHintsClean(t *testing.T) {
	sty := styles.New(false)
	if hints := pruneNextStepHints(sty, "", 0, 0, 0); len(hints) != 0 {
		t.Fatalf("clean prune should have no hints, got %v", hints)
	}
}

func TestPruneNextStepHintsDirty(t *testing.T) {
	sty := styles.New(false)
	hints := pruneNextStepHints(sty, "", 1, 0, 0)
	if len(hints) < 2 {
		t.Fatalf("expected audit + retry hints, got %v", hints)
	}
	withPending := pruneNextStepHints(sty, "srv-1", 0, 0, 1)
	if len(withPending) != 2 {
		t.Fatalf("expected audit + retry-component (pending async hint is rendered separately), got %v", withPending)
	}
}
