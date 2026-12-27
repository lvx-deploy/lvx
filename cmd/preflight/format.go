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

package preflight

import (
	"fmt"
	"strings"

	"lvx-deploy/internal/clioutput"
	"lvx-deploy/internal/clioutput/styles"
)

// preflightCheckNameWidth fits Service Quotas quota names (e.g. Running On-Demand Standard …).
const preflightCheckNameWidth = 64

func preflightCommandHeader(sty *styles.Styles, projectName, projectID string, headerEntries []clioutput.HeaderEntry) string {
	return clioutput.RenderCommandHeaderCompact(sty, "Preflight", projectName, projectID, headerEntries)
}

func formatPreflightFailureText(sty *styles.Styles, projectName, projectID string, headerEntries []clioutput.HeaderEntry, credResult PreflightResult, omitHeader bool) string {
	doc := clioutput.NewDocument(sty)
	if !omitHeader {
		doc.CommandHeader(preflightCommandHeader(sty, projectName, projectID, headerEntries))
	}
	doc.AppendBlock(renderCheckLine(sty, credResult))
	if body := renderFixesBody(sty, []PreflightResult{credResult}); body != "" {
		doc.Section("Fixes", body)
	}
	doc.ResultTerminal(clioutput.ErrorLine(sty, "NOT READY"), clioutput.PreflightResultCountsDetail(1, 0))
	return doc.String()
}

func formatPreflightSuccessText(sty *styles.Styles, projectName, projectID string, headerEntries []clioutput.HeaderEntry, summary *summary, omitHeader bool) string {
	doc := clioutput.NewDocument(sty)
	if !omitHeader {
		doc.CommandHeader(preflightCommandHeader(sty, projectName, projectID, headerEntries))
	}
	doc.AppendBlock(strings.TrimSuffix(renderGroupedChecks(sty, summary.Checks), "\n"))
	if body := renderFixesBody(sty, summary.Checks); body != "" {
		doc.Section("Fixes", body)
	}
	var overallDisplay string
	if summary.Overall == "READY" {
		overallDisplay = clioutput.SuccessLine(sty, summary.Overall)
	} else {
		overallDisplay = clioutput.WarnLine(sty, summary.Overall)
	}
	doc.ResultTerminal(overallDisplay, clioutput.PreflightResultCountsDetail(summary.FailedCount, summary.WarnCount))
	return doc.String()
}

func renderCheckLine(sty *styles.Styles, check PreflightResult) string {
	label := clioutput.StatusBadge(sty, check.Status) + " "
	if check.ErrCode != "" {
		return fmt.Sprintf("%s%-*s %s (code=%s)", label, preflightCheckNameWidth, check.Name, check.Detail, check.ErrCode)
	}
	return fmt.Sprintf("%s%-*s %s", label, preflightCheckNameWidth, check.Name, check.Detail)
}

func renderFixesBody(sty *styles.Styles, checks []PreflightResult) string {
	var entries []clioutput.FixEntry
	for _, c := range checks {
		if c.Fix == "" || (c.Status != "FAIL" && c.Status != "WARN") {
			continue
		}
		kind := clioutput.CheckboxFail
		if c.Status == "WARN" {
			kind = clioutput.CheckboxWarn
		}
		entries = append(entries, clioutput.FixEntry{Name: c.Name, Fix: c.Fix, Kind: kind})
	}
	return clioutput.FormatFixesBody(sty, entries)
}

func renderGroupedChecks(sty *styles.Styles, checks []PreflightResult) string {
	var lines []string
	var currentGroup string
	for _, check := range checks {
		if check.Status == "SKIP" {
			continue
		}
		if check.Group != "" && check.Group != currentGroup {
			if currentGroup != "" {
				lines = append(lines, "")
			}
			lines = append(lines, strings.TrimSuffix(clioutput.FormatGroupTitle(sty, check.Group), "\n"))
			currentGroup = check.Group
		}
		lines = append(lines, renderCheckLine(sty, check))
	}
	return strings.Join(lines, "\n")
}
