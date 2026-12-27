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
	"lvx-deploy/internal/clioutput/styles"
	"lvx-deploy/internal/types/common"
)

// StyleTaskStatus styles a staging task status label.
// RUNNING→Info, SUCCEEDED→Success, FAILED/CANCELLED→Error, else plain.
func StyleTaskStatus(sty *styles.Styles, status common.StagingTaskStatus) string {
	label := string(status)
	if sty == nil {
		return label
	}
	switch status {
	case common.StagingTaskStatusRunning:
		return sty.Info(label)
	case common.StagingTaskStatusSucceeded:
		return sty.Success(label)
	case common.StagingTaskStatusFailed, common.StagingTaskStatusCancelled:
		return sty.Error(label)
	default:
		return label
	}
}

// StyleWorkerStatus styles a staging worker status label.
// RUNNING→Info, ERROR/STOPPED→Error, else plain.
func StyleWorkerStatus(sty *styles.Styles, status common.StagingWorkerStatus) string {
	label := string(status)
	if sty == nil {
		return label
	}
	switch status {
	case common.StagingWorkerStatusRunning:
		return sty.Info(label)
	case common.StagingWorkerStatusError, common.StagingWorkerStatusStopped:
		return sty.Error(label)
	default:
		return label
	}
}

// BoldHeading styles a section heading with bold emphasis.
func BoldHeading(sty *styles.Styles, title string) string {
	if sty == nil {
		return title
	}
	return sty.Bold(title)
}

// DeploySessionHeading styles deploy stream session titles (h1): bold + underline.
func DeploySessionHeading(sty *styles.Styles, title string) string {
	if sty == nil {
		return title
	}
	return sty.BoldUnderline(title)
}

// DeployPhaseHeading styles deploy stream phase titles (h2): bold, not underlined.
func DeployPhaseHeading(sty *styles.Styles, title string) string {
	if sty == nil {
		return title
	}
	return sty.Bold(title)
}

// DeploySubphaseHeading styles deploy stream subphase titles (h3): cyan, not bold.
func DeploySubphaseHeading(sty *styles.Styles, title string) string {
	if sty == nil {
		return title
	}
	return sty.Info(title)
}

// SuccessLine styles a success line (green).
func SuccessLine(sty *styles.Styles, text string) string {
	if sty == nil {
		return text
	}
	return sty.Success(text)
}

// InfoLine styles an info line (cyan).
func InfoLine(sty *styles.Styles, text string) string {
	if sty == nil {
		return text
	}
	return sty.Info(text)
}

// ActivityLine styles inline in-flight work (muted gray), e.g. resolve progress
// before a trailing status glyph ("done" / "failed").
func ActivityLine(sty *styles.Styles, text string) string {
	if sty == nil {
		return text
	}
	return sty.Activity(text)
}

// BoldInfoLine styles text as bold info (bold cyan).
func BoldInfoLine(sty *styles.Styles, text string) string {
	if sty == nil {
		return text
	}
	return sty.BoldInfo(text)
}

// BrandHeaderTitleLine styles the product display name with a left-to-right brand
// gradient when colors are enabled. Command descriptors are appended without color.
func BrandHeaderTitleLine(sty *styles.Styles, text string) string {
	if sty == nil || !sty.Enabled() {
		return text
	}
	return formatBrandHeaderTitleGradient(text)
}

// WarnLine styles a warning line (yellow).
func WarnLine(sty *styles.Styles, text string) string {
	if sty == nil {
		return text
	}
	return sty.Warning(text)
}

// ErrorLine styles an error detail line (red).
func ErrorLine(sty *styles.Styles, text string) string {
	if sty == nil {
		return text
	}
	return sty.Error(text)
}
