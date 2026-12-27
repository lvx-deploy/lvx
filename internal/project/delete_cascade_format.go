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

package project

import (
	"fmt"
	"strings"

	"lvx-deploy/internal/clioutput"
	"lvx-deploy/internal/clioutput/styles"
	"lvx-deploy/internal/types/common"
)

// FormatCascadePreview renders the list of components that cascade delete will plan for deletion.
func FormatCascadePreview(blockers, pendingOnly []LiveComponent, projectName, projectID string, sty *styles.Styles) string {
	if sty == nil {
		sty = styles.New(styles.DetectEnabled())
	}

	doc := clioutput.NewDocument(sty)
	var lines []string
	lines = append(lines, clioutput.BoldHeading(sty, "Cascade delete:"))
	lines = append(lines, "")
	for _, blocker := range blockers {
		lines = append(lines, "  "+liveComponentLabel(blocker))
	}
	lines = append(lines, fmt.Sprintf("  %s: %s (%s)", common.ComponentKindProject, projectName, projectID))
	doc.AppendBlock(strings.Join(lines, "\n"))

	if len(pendingOnly) > 0 {
		doc.EnsureGap()
		var pending []string
		pending = append(pending, clioutput.BoldHeading(sty, "Planned but not yet deployed (will be removed from plan):"))
		pending = append(pending, "")
		for _, item := range pendingOnly {
			pending = append(pending, "  "+liveComponentLabel(item))
		}
		doc.AppendLines(pending...)
	}
	doc.EnsureGap()
	return doc.String()
}

// FormatShellDeletePreview renders pending plan-only components for shell-only project delete.
func FormatShellDeletePreview(pendingOnly []LiveComponent, sty *styles.Styles) string {
	if len(pendingOnly) == 0 {
		return ""
	}
	if sty == nil {
		sty = styles.New(styles.DetectEnabled())
	}

	doc := clioutput.NewDocument(sty)
	var lines []string
	lines = append(lines, clioutput.BoldHeading(sty, "Planned but not yet deployed (will be removed from plan):"))
	lines = append(lines, "")
	for _, item := range pendingOnly {
		lines = append(lines, "  "+liveComponentLabel(item))
	}
	doc.AppendBlock(strings.Join(lines, "\n"))
	doc.EnsureGap()
	return doc.String()
}

// FormatCascadePlannedSummary summarizes components planned besides the project root.
func FormatCascadePlannedSummary(planned []CascadePlannedComponent) string {
	var deletes []string
	var removed []string
	for _, item := range planned {
		if item.Kind == common.ComponentKindProject {
			continue
		}
		label := liveComponentLabel(LiveComponent{
			Kind: item.Kind,
			ID:   item.ID,
			Name: item.Name,
		})
		if item.Removed {
			removed = append(removed, label)
			continue
		}
		deletes = append(deletes, label)
	}

	var parts []string
	if len(deletes) > 0 {
		parts = append(parts, "Also planned for deletion: "+strings.Join(deletes, ", "))
	}
	if len(removed) > 0 {
		parts = append(parts, "Removed from plan: "+strings.Join(removed, ", "))
	}
	return strings.Join(parts, ". ")
}
