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
	"bytes"
	"fmt"
	"io"
	"strings"

	"lvx-deploy/internal/clioutput"
	"lvx-deploy/internal/clioutput/styles"
	"lvx-deploy/internal/deploy"
	"lvx-deploy/internal/orphan"
)

// HeaderEntries builds provider / region / account context for audit and prune headers.
func HeaderEntries(region, accountID string) []clioutput.HeaderEntry {
	entries := []clioutput.HeaderEntry{
		{Key: "Provider", Value: "AWS"},
		{Key: "Region", Value: region},
	}
	if strings.TrimSpace(accountID) != "" {
		entries = append(entries, clioutput.HeaderEntry{Key: "Account", Value: accountID})
	}
	return entries
}

// FormatCommandHeaderBlock returns the compact command header plus the gap before the first section.
func FormatCommandHeaderBlock(sty *styles.Styles, commandTitle, projectName, projectID, region, accountID string) string {
	doc := clioutput.NewDocument(sty)
	doc.CommandHeader(clioutput.RenderCommandHeaderCompact(sty, commandTitle, projectName, projectID, HeaderEntries(region, accountID)))
	doc.EnsureGap()
	return doc.String()
}

// WriteDocumentHeader prints the compact command header for audit or prune.
func WriteDocumentHeader(p clioutput.Presenter, sty *styles.Styles, commandTitle, projectName, projectID, region, accountID string) error {
	return clioutput.PresentBlock(p, FormatCommandHeaderBlock(sty, commandTitle, projectName, projectID, region, accountID))
}

// OrphanScopeIntro returns the scope line for the Orphaned Resources section (prune only).
func OrphanScopeIntro(componentID string) string {
	if strings.TrimSpace(componentID) != "" {
		return fmt.Sprintf("Scope: component %s", strings.TrimSpace(componentID))
	}
	return "Scope: all orphaned resources"
}

// FormatOrphanResourcesSection returns the Orphaned Resources section block including optional intro.
func FormatOrphanResourcesSection(sty *styles.Styles, intro string) string {
	return formatSectionDocument(sty, "Orphaned Resources", intro)
}

// FormatSectionDocument renders a titled section as a document fragment.
func FormatSectionDocument(sty *styles.Styles, title, body string) string {
	return formatSectionDocument(sty, title, body)
}

func formatSectionDocument(sty *styles.Styles, title, body string) string {
	doc := clioutput.NewDocument(sty)
	doc.Section(title, body)
	return doc.String()
}

// OrphanFindingsOpts configures orphan table output shared by audit and prune.
type OrphanFindingsOpts struct {
	// ForPrune changes zero and found messaging for delete intent.
	ForPrune      bool
	ComponentID   string
	ShowNextSteps bool
	Region        string
}

// WriteOrphanFindings renders zero-orphan or table (+ optional audit next steps) after the section header.
func WriteOrphanFindings(p clioutput.Presenter, sty *styles.Styles, result *orphan.ScanResult, opts OrphanFindingsOpts) error {
	if result.OrphanCount == 0 {
		return clioutput.PresentBlock(p, ZeroOrphansLine(sty, result, opts))
	}

	if opts.ForPrune {
		resourceWord := "resources"
		if result.OrphanCount == 1 {
			resourceWord = "resource"
		}
		intro := fmt.Sprintf("Found %d orphaned %s to delete:\n\n", result.OrphanCount, resourceWord)
		if err := clioutput.PresentBlock(p, intro); err != nil {
			return err
		}
	}

	headers := []string{"COMPONENT ID", "RESOURCE TYPE", "RESOURCE ID"}
	rows := make([][]string, 0, len(result.Records))
	for _, record := range result.Records {
		rows = append(rows, []string{record.ComponentID, record.ResourceType, record.ResourceID})
	}
	if err := p.WriteTable(headers, rows); err != nil {
		return err
	}

	if opts.ShowNextSteps {
		nextSteps := FormatAuditNextSteps(sty, opts.Region, DistinctComponentIDs(result.Records), false)
		if err := clioutput.PresentBlock(p, nextSteps); err != nil {
			return err
		}
	}
	return nil
}

// ZeroOrphansLine is the success-glyph line when no orphans were found.
func ZeroOrphansLine(sty *styles.Styles, result *orphan.ScanResult, opts OrphanFindingsOpts) string {
	if opts.ForPrune {
		msg := "No orphaned resources found to delete"
		if id := strings.TrimSpace(opts.ComponentID); id != "" {
			msg = fmt.Sprintf("No orphaned resources found to delete for component %s", id)
		}
		return clioutput.StatusLine(sty, clioutput.CheckboxSuccess, msg) + "\n"
	}
	msg := fmt.Sprintf("No orphaned resources found (%d managed resources scanned)", result.Scanned)
	return msg + "\n"
}

// FormatAuditNextSteps renders audit next-step hints after the Result footer.
func FormatAuditNextSteps(sty *styles.Styles, region string, componentIDs []string, staleJournal bool) string {
	body := formatAuditNextStepsBody(region, componentIDs, staleJournal)
	if body == "" {
		return ""
	}
	return formatSectionDocument(sty, "Next Steps", body)
}

func formatAuditNextStepsBody(region string, componentIDs []string, staleJournal bool) string {
	reg := clioutput.DefaultMessageRegistry
	var hints []string
	hints = append(hints, reg.Get(clioutput.InfoAuditPruneAllHint, region).Details)
	if len(componentIDs) > 1 {
		hints = append(hints, reg.Get(clioutput.InfoAuditPruneComponentHint).Details)
	}
	if staleJournal {
		hints = append(hints, reg.Get(clioutput.InfoAuditStaleJournalDeployHint).Details)
	}
	return clioutput.JoinPeerCommandHints(hints)
}

// FormatStaleJournalSectionHeader renders the Stale Journal References section through the table intro.
func FormatStaleJournalSectionHeader(sty *styles.Styles, staleEntries []deploy.StaleJournalEntry) string {
	word := "references"
	if len(staleEntries) == 1 {
		word = "reference"
	}
	intro := fmt.Sprintf(
		"Found %d stale journal %s (state journal points at AWS resources that are gone):",
		len(staleEntries), word,
	)
	doc := clioutput.NewDocument(sty)
	doc.Section("Stale Journal References", intro)
	doc.AppendLine("")
	return doc.String()
}

// DistinctComponentIDs returns unique component IDs from orphan records.
func DistinctComponentIDs(records []orphan.Record) []string {
	seen := make(map[string]struct{})
	ids := make([]string, 0)
	for _, r := range records {
		if r.ComponentID == "" {
			continue
		}
		if _, ok := seen[r.ComponentID]; !ok {
			seen[r.ComponentID] = struct{}{}
			ids = append(ids, r.ComponentID)
		}
	}
	return ids
}

// FormatAuditSummaryLine builds the Result footer detail for audit (clean / stale-only outcomes).
func FormatAuditSummaryLine(orphanCount, scanned, staleCount int) string {
	parts := []string{fmt.Sprintf("%d orphans", orphanCount)}
	if staleCount > 0 {
		parts = append(parts, fmt.Sprintf("%d stale journal references", staleCount))
	}
	parts = append(parts, fmt.Sprintf("%d scanned", scanned))
	return strings.Join(parts, ", ")
}

func formatAuditOrphansFoundLabel(orphanCount int) string {
	word := "resources"
	if orphanCount == 1 {
		word = "resource"
	}
	return fmt.Sprintf("%d orphaned %s found", orphanCount, word)
}

func formatAuditOrphansFoundDetail(scanned, staleCount int) string {
	var parts []string
	if staleCount > 0 {
		word := "references"
		if staleCount == 1 {
			word = "reference"
		}
		parts = append(parts, fmt.Sprintf("%d stale journal %s", staleCount, word))
	}
	parts = append(parts, fmt.Sprintf("%d scanned", scanned))
	return strings.Join(parts, ", ")
}

// FormatAuditResultFooter returns the audit Result block from orphan and stale journal counts.
func FormatAuditResultFooter(sty *styles.Styles, orphanResult *orphan.ScanResult, staleCount int) string {
	doc := clioutput.NewDocument(sty)
	doc.EnsureGap()
	writeAuditResultFooter(doc, sty, orphanResult, staleCount)
	return doc.String()
}

// FormatPruneCleanFooter returns the prune Result footer when no orphans were found.
func FormatPruneCleanFooter(sty *styles.Styles) string {
	doc := clioutput.NewDocument(sty)
	doc.EnsureGap()
	doc.Result(clioutput.SuccessLine(sty, "CLEAN"), "0 orphans")
	return doc.String()
}

// FormatPruneResultFooter returns the prune Result footer after deletion progress.
func FormatPruneResultFooter(sty *styles.Styles, resultLabel, detail string) string {
	doc := clioutput.NewDocument(sty)
	doc.EnsureGap()
	doc.Result(resultLabel, detail)
	return doc.String()
}

func writeAuditResultFooter(doc *clioutput.Document, sty *styles.Styles, orphanResult *orphan.ScanResult, staleCount int) {
	writeAuditResultFooterTerminal(doc, sty, orphanResult, staleCount, false)
}

func writeAuditResultFooterTerminal(doc *clioutput.Document, sty *styles.Styles, orphanResult *orphan.ScanResult, staleCount int, terminal bool) {
	var label, summary string
	switch {
	case orphanResult.OrphanCount > 0:
		label = formatAuditOrphansFoundLabel(orphanResult.OrphanCount)
		summary = formatAuditOrphansFoundDetail(orphanResult.Scanned, staleCount)
	case staleCount > 0:
		label = clioutput.WarnLine(sty, fmt.Sprintf("%d STALE JOURNAL REFERENCES", staleCount))
		summary = FormatAuditSummaryLine(orphanResult.OrphanCount, orphanResult.Scanned, staleCount)
	default:
		label = clioutput.SuccessLine(sty, "CLEAN")
		summary = FormatAuditSummaryLine(orphanResult.OrphanCount, orphanResult.Scanned, staleCount)
	}
	if terminal {
		doc.ResultTerminal(label, summary)
	} else {
		doc.Result(label, summary)
	}
}

// FormatAuditCleanReport builds the zero-orphan audit report (header through Result) for tests.
func FormatAuditCleanReport(sty *styles.Styles, projectName, projectID, region string, scanned int) string {
	doc := clioutput.NewDocument(sty)
	doc.CommandHeader(clioutput.RenderCommandHeaderCompact(sty, "Audit", projectName, projectID, HeaderEntries(region, "")))
	doc.Section("Orphaned Resources", "")
	doc.AppendLine(strings.TrimSuffix(ZeroOrphansLine(sty, &orphan.ScanResult{Scanned: scanned}, OrphanFindingsOpts{}), "\n"))
	writeAuditResultFooterTerminal(doc, sty, &orphan.ScanResult{Scanned: scanned}, 0, true)
	return doc.String()
}

// WriteStaleJournalSection renders the stale journal table when entries are present.
func WriteStaleJournalSection(p clioutput.Presenter, sty *styles.Styles, staleEntries []deploy.StaleJournalEntry) error {
	if len(staleEntries) == 0 {
		return nil
	}

	if err := clioutput.PresentBlock(p, FormatStaleJournalSectionHeader(sty, staleEntries)); err != nil {
		return err
	}

	headers := []string{"COMPONENT ID", "RESOURCE KEY", "REFERENCE"}
	rows := make([][]string, 0, len(staleEntries))
	for _, entry := range staleEntries {
		componentID := entry.ComponentID
		if entry.ComponentKind == "network" && componentID != "" {
			componentID = entry.ComponentKind + " (" + componentID + ")"
		}
		rows = append(rows, []string{componentID, entry.ResourceKey, entry.ResourceRef})
	}
	return p.WriteTable(headers, rows)
}

// FormatAuditFollowUpSections returns post-Result next-step sections (no leading newline).
func FormatAuditFollowUpSections(sty *styles.Styles, orphanResult *orphan.ScanResult, staleEntries []deploy.StaleJournalEntry) string {
	if orphanResult == nil {
		orphanResult = &orphan.ScanResult{}
	}
	if orphanResult.OrphanCount > 0 {
		return FormatAuditNextSteps(sty, orphanResult.Region, DistinctComponentIDs(orphanResult.Records), len(staleEntries) > 0)
	}
	if len(staleEntries) > 0 {
		return formatSectionDocument(sty, "Next Steps", clioutput.DefaultMessageRegistry.Get(clioutput.InfoAuditStaleJournalDeployHint).Details)
	}
	return ""
}

// CommandHeaderCompact renders the audit/prune compact header from local project context.
func CommandHeaderCompact(sty *styles.Styles, commandTitle, projectName, projectID, region, accountID string) string {
	return clioutput.RenderCommandHeaderCompact(sty, commandTitle, projectName, projectID, HeaderEntries(region, accountID))
}

// FormatAuditReport builds the full audit command document for a single Write.
// When omitHeader is true, the header was already printed via CompactPage.Start.
func FormatAuditReport(sty *styles.Styles, projectName, projectID, region, accountID string, orphanResult *orphan.ScanResult, staleEntries []deploy.StaleJournalEntry, omitHeader bool) (string, error) {
	if orphanResult == nil {
		orphanResult = &orphan.ScanResult{}
	}
	var buf bytes.Buffer
	p := clioutput.NewTestConsolePresenter(&buf, io.Discard)
	if !omitHeader {
		if err := WriteDocumentHeader(p, sty, "Audit", projectName, projectID, region, accountID); err != nil {
			return "", err
		}
	}
	if err := clioutput.PresentBlock(p, FormatOrphanResourcesSection(sty, "")); err != nil {
		return "", err
	}
	findingsOpts := OrphanFindingsOpts{Region: orphanResult.Region}
	if err := WriteOrphanFindings(p, sty, orphanResult, findingsOpts); err != nil {
		return "", err
	}
	if err := WriteStaleJournalSection(p, sty, staleEntries); err != nil {
		return "", err
	}
	if err := clioutput.PresentBlock(p, FormatAuditResultFooter(sty, orphanResult, len(staleEntries))); err != nil {
		return "", err
	}
	if followUp := FormatAuditFollowUpSections(sty, orphanResult, staleEntries); followUp != "" {
		if err := clioutput.PresentBlock(p, followUp); err != nil {
			return "", err
		}
	}
	return buf.String(), nil
}

// FormatPruneScanReport builds the prune scan document through findings (before confirm/delete).
// When omitHeader is true, the header was already printed via CompactPage.Start.
func FormatPruneScanReport(sty *styles.Styles, projectName, projectID, region, accountID, componentID string, result *orphan.ScanResult, omitHeader bool) (string, error) {
	if result == nil {
		result = &orphan.ScanResult{}
	}
	var buf bytes.Buffer
	p := clioutput.NewTestConsolePresenter(&buf, io.Discard)
	if !omitHeader {
		if err := WriteDocumentHeader(p, sty, "Prune", projectName, projectID, region, accountID); err != nil {
			return "", err
		}
	}
	if err := clioutput.PresentBlock(p, FormatOrphanResourcesSection(sty, OrphanScopeIntro(componentID))); err != nil {
		return "", err
	}
	findingsOpts := OrphanFindingsOpts{
		ForPrune:    true,
		ComponentID: componentID,
	}
	if err := WriteOrphanFindings(p, sty, result, findingsOpts); err != nil {
		return "", err
	}
	if result.OrphanCount == 0 {
		if err := clioutput.PresentBlock(p, FormatPruneCleanFooter(sty)); err != nil {
			return "", err
		}
	}
	return buf.String(), nil
}
