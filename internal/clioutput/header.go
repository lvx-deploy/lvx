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
	"lvx-deploy/internal/defaults"
)

// HeaderEntry is a key-value pair rendered on the compact header context line.
type HeaderEntry struct {
	Key   string
	Value string
}

// RenderCommandHeaderCompact renders a title and an optional context line
// in the terminal's default foreground color.
func RenderCommandHeaderCompact(sty *styles.Styles, commandTitle, projectName, projectID string, entries []HeaderEntry) string {
	title := renderCompactCommandHeaderTitle(sty, commandTitle)

	lines := []string{title}
	if context := formatHeaderContextLine(projectName, projectID, entries); context != "" {
		lines = append(lines, context)
	}
	return strings.Join(lines, "\n")
}

// RenderPlanHeaderCompact renders the plan command header (RenderCommandHeaderCompact with title "Plan").
func RenderPlanHeaderCompact(sty *styles.Styles, projectName, projectID string, entries []HeaderEntry) string {
	return RenderCommandHeaderCompact(sty, "Plan", projectName, projectID, entries)
}

// renderCompactCommandHeaderTitle renders the brand name with a gradient and an optional
// command descriptor (e.g. "Plan") in the default terminal foreground (no color).
func renderCompactCommandHeaderTitle(sty *styles.Styles, commandTitle string) string {
	title := BrandHeaderTitleLine(sty, defaults.ProductDisplayName)
	if t := strings.TrimSpace(commandTitle); t != "" {
		title += " " + t
	}
	return title
}

func formatHeaderContextLine(projectName, projectID string, entries []HeaderEntry) string {
	var segments []string

	if project := formatHeaderProjectSegment(projectName, projectID); project != "" {
		segments = append(segments, project)
	}
	if cloud := formatHeaderCloudSegment(entries); cloud != "" {
		segments = append(segments, cloud)
	}
	for _, e := range entries {
		switch e.Key {
		case "Provider", "Region", "Account":
			continue
		}
		if v := strings.TrimSpace(e.Value); v != "" {
			segments = append(segments, fmt.Sprintf("%s: %s", e.Key, v))
		}
	}
	return strings.Join(segments, " • ")
}

func formatHeaderProjectSegment(projectName, projectID string) string {
	switch {
	case projectName != "" && projectID != "":
		return fmt.Sprintf("%s (%s)", projectName, projectID)
	case projectName != "":
		return projectName
	case projectID != "":
		return projectID
	default:
		return ""
	}
}

func formatHeaderCloudSegment(entries []HeaderEntry) string {
	provider := normalizeHeaderProvider(headerEntryValue(entries, "Provider"))
	region := headerEntryValue(entries, "Region")
	account := headerAccountDisplay(headerEntryValue(entries, "Account"))

	var base string
	switch {
	case provider != "" && region != "":
		base = provider + " " + region
	case provider != "":
		base = provider
	case region != "":
		base = region
	default:
		return ""
	}
	if account != "" {
		return base + " (" + account + ")"
	}
	return base
}

func normalizeHeaderProvider(provider string) string {
	switch strings.ToLower(strings.TrimSpace(provider)) {
	case "aws":
		return "AWS"
	default:
		return strings.TrimSpace(provider)
	}
}

func headerAccountDisplay(account string) string {
	account = strings.TrimSpace(account)
	if account == "" || account == "(default)" {
		return ""
	}
	return account
}

func headerEntryValue(entries []HeaderEntry, key string) string {
	for _, e := range entries {
		if e.Key == key {
			return strings.TrimSpace(e.Value)
		}
	}
	return ""
}

// AppendSection appends a lightweight section: bold title and body without full-width rules.
func AppendSection(lines []string, sty *styles.Styles, title, body string) []string {
	if len(lines) > 0 && lines[len(lines)-1] != "" {
		lines = append(lines, "")
	}
	lines = append(lines, BoldHeading(sty, title))
	lines = append(lines, "")
	if body != "" {
		lines = append(lines, body)
	}
	return lines
}
