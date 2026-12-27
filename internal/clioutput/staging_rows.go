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
	"fmt"
	"strings"

	"lvx-deploy/internal/clioutput/styles"
	"lvx-deploy/internal/types/common"
)

// Staging status table layout (lvx staging): fixed name column + status detail.
const (
	StagingStatusNameWidth  = 22
	StagingStatusSubIndent  = "           "
	stagingTaskStatusColumn = len("SUCCEEDED")
	stagingStatusDetailGap  = 5
)

// FormatStagingTaskStatusDetail aligns task status labels before the detail column.
func FormatStagingTaskStatusDetail(sty *styles.Styles, status common.StagingTaskStatus, detail string) string {
	statusStr := StyleTaskStatus(sty, status)
	if detail == "" {
		return statusStr
	}
	pad := stagingTaskStatusColumn - len(string(status))
	if pad < 0 {
		pad = 0
	}
	return statusStr + strings.Repeat(" ", pad+stagingStatusDetailGap) + detail
}

// FormatStagingAssetRow formats one model/image row: "  name…  STATUS     detail".
func FormatStagingAssetRow(name, statusDetail string) string {
	return fmt.Sprintf("  %-*s %s", StagingStatusNameWidth, name, statusDetail)
}

// FormatStagingSubRow formats a sub-line under an asset row (boot, heartbeat, CloudWatch).
func FormatStagingSubRow(text string) string {
	return StagingStatusSubIndent + text
}

// FormatStagingBodyLine formats a two-space-indented line (errors, warnings, empty lists).
func FormatStagingBodyLine(text string) string {
	return "  " + text
}

// FormatStagingEmptyList formats "  No models" / "  No images".
func FormatStagingEmptyList(noun string) string {
	return FormatStagingBodyLine("No " + noun)
}

// FormatStagingWorkerHeader formats the model-staging worker summary line.
func FormatStagingWorkerHeader(instanceID, statusStyled, launchDetail string) string {
	return fmt.Sprintf("  Worker:  %s   %s%s", instanceID, statusStyled, launchDetail)
}
