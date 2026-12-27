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
	"context"
	"fmt"
	"strings"

	"lvx-deploy/internal/types/plan"
)

// RuntimeResolveSummaryInput is local catalog context for PrintResolvedRuntimeSummary.
type RuntimeResolveSummaryInput struct {
	CatalogRef       string
	CatalogTaggedURI string
	RegistryTag      string
	GitHubLatestTag  string
}

// PrintResolvedRuntimeSummary prints catalog context and pinned runtime fields after resolve (-v).
func PrintResolvedRuntimeSummary(ctx context.Context, resolved plan.RuntimeResolution, trace RuntimeResolveSummaryInput) {
	if !ResolveVerbose(ctx) {
		return
	}
	catalogLine := runtimeCatalogSummaryLine(trace.CatalogRef, trace.CatalogTaggedURI)
	lines := resolvedRuntimeSummaryLines(resolved, trace)
	if catalogLine == "" && len(lines) == 0 {
		return
	}
	sw := streamWriterFromContext(ctx)
	_ = sw.WriteLine("")
	if catalogLine != "" {
		_ = sw.WriteLine(catalogLine)
		_ = sw.WriteLine("")
	}
	if len(lines) > 0 {
		_ = sw.WriteLine(BoldHeading(sw.Sty, resolveDetailIndent+resolvedRuntimeSummaryTitle))
		_ = sw.WriteLine("")
		for _, line := range lines {
			_ = sw.WriteLine(line)
		}
		_ = sw.WriteLine("")
	}
}

func runtimeCatalogSummaryLine(catalogRef, catalogTaggedURI string) string {
	catalogRef = strings.TrimSpace(catalogRef)
	catalogTaggedURI = strings.TrimSpace(catalogTaggedURI)
	if catalogRef == "" || catalogTaggedURI == "" {
		return ""
	}
	return resolveDetailIndent + fmt.Sprintf("catalog: %s → %s", catalogRef, catalogTaggedURI)
}

func resolvedRuntimeSummaryLines(resolved plan.RuntimeResolution, trace RuntimeResolveSummaryInput) []string {
	var lines []string
	if resolved.Runtime != "" {
		lines = append(lines, modelSummaryLine("Type:", string(resolved.Runtime)))
	}
	if resolved.Tag != "" {
		lines = append(lines, modelSummaryLine("Tag:", resolved.Tag))
	}
	if resolved.Digest != "" {
		lines = append(lines, modelSummaryLine("Digest:", resolved.Digest))
	}
	if resolved.UpstreamImageRef != "" {
		lines = append(lines, modelSummaryLine("Upstream image:", resolved.UpstreamImageRef))
	}
	if resolved.FullSizeBytes > 0 {
		lines = append(lines, modelSummaryLine("Image size:", formatResolveSizeBytes(resolved.FullSizeBytes)))
	}
	if tag := strings.TrimSpace(trace.RegistryTag); tag != "" {
		lines = append(lines, modelSummaryLine("Registry tag:", tag))
	}
	if tag := strings.TrimSpace(trace.GitHubLatestTag); tag != "" {
		lines = append(lines, modelSummaryLine("GitHub release:", tag))
	}
	return lines
}
