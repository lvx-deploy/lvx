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

package report

import (
	"strings"
	"testing"

	"lvx-deploy/internal/clioutput"
	"lvx-deploy/internal/clioutput/styles"
)

func TestPruneDeletionStreamGolden(t *testing.T) {
	t.Parallel()

	sty := styles.New(false)
	var b strings.Builder
	b.WriteString(FormatSectionDocument(sty, "Deletion", ""))
	b.WriteString(FormatPruneDeleteProgressLine(1, 3, "security_group", "sg-orphan01", " (may take a few minutes)"))
	b.WriteString(FormatPruneDeleteProgressLine(2, 3, "iam_role", "lvx-orphan-role", ""))
	b.WriteString(FormatPruneDeletePendingDetail(sty, ""))
	b.WriteString(FormatPruneDeleteProgressLine(3, 3, "s3_bucket", "lvx-deploy-prj-test", ""))
	b.WriteString(FormatPruneDeleteErrorDetail(sty, "AccessDenied: insufficient permissions"))
	b.WriteString(FormatPruneResultFooter(sty, clioutput.SuccessLine(sty, "COMPLETE"), "deleted=1, failed=1, pending=1, skipped=0"))

	got := b.String()
	clioutput.AssertDocumentInvariants(t, "prune_deletion_stream", got)
	clioutput.AssertGolden(t, "prune_deletion_stream", got)
}
