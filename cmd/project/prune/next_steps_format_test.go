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
	"strings"
	"testing"

	"lvx-deploy/internal/clioutput"
	"lvx-deploy/internal/clioutput/styles"
	orphanreport "lvx-deploy/internal/orphan/report"
)

func TestPruneNextStepsGolden(t *testing.T) {
	t.Parallel()

	sty := styles.New(false)
	hints := pruneNextStepHints(sty, "srv-test1234", 1, 0, 1)
	if len(hints) == 0 {
		t.Fatal("expected hints for partial prune")
	}

	reg := clioutput.DefaultMessageRegistry
	var b strings.Builder
	b.WriteString(orphanreport.FormatPruneResultFooter(
		sty,
		clioutput.ErrorLine(sty, "COMPLETED WITH ERRORS"),
		clioutput.PruneResultCountsDetail(2, 1, 1, 0),
	))
	b.WriteString(reg.Get(clioutput.InfoPrunePendingAsyncHint).Details)
	b.WriteString("\n\n")
	b.WriteString(orphanreport.FormatSectionDocument(sty, "Next Steps", clioutput.JoinPeerCommandHints(hints)))

	got := b.String()
	clioutput.AssertDocumentInvariants(t, "prune_next_steps", got)
	clioutput.AssertGolden(t, "prune_next_steps", got)
}
