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
	"fmt"

	"lvx-deploy/internal/clioutput"
	"lvx-deploy/internal/clioutput/styles"
)

// FormatPruneDeleteProgressLine formats one in-flight prune delete row (includes trailing newline).
func FormatPruneDeleteProgressLine(lineIdx, total int, resourceType, resourceID, slowSuffix string) string {
	return fmt.Sprintf("  %d/%d Deleting %-22s  %s%s\n", lineIdx, total, resourceType, resourceID, slowSuffix)
}

// FormatPruneDeleteSkippedLine formats one skipped prune row (includes trailing newline).
func FormatPruneDeleteSkippedLine(lineIdx, total int, resourceType, resourceID string) string {
	return fmt.Sprintf("  %d/%d Skipping %-22s  %s\n", lineIdx, total, resourceType, resourceID)
}

// FormatPruneDeletePendingDetail formats an indented async pending note (includes trailing newline).
func FormatPruneDeletePendingDetail(sty *styles.Styles, note string) string {
	if note == "" {
		note = "deletion initiated; AWS is still processing it asynchronously"
	}
	return fmt.Sprintf("       %s\n", clioutput.InfoLine(sty, note))
}

// FormatPruneDeleteErrorDetail formats an indented delete failure line (includes trailing newline).
func FormatPruneDeleteErrorDetail(sty *styles.Styles, message string) string {
	return fmt.Sprintf("       %s\n", clioutput.ErrorLine(sty, message))
}
