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
	"sort"
	"strings"

	"lvx-deploy/internal/types/common"
	"lvx-deploy/internal/types/plan"
)

const resolveModelSummaryLabelWidth = 24

// PrintResolvedModelSummary prints a human-readable LVX summary after Hugging Face resolve (-v).
func PrintResolvedModelSummary(ctx context.Context, resolved plan.ModelResolution) {
	if !ResolveVerbose(ctx) {
		return
	}
	lines := resolvedModelSummaryLines(resolved.Source.HuggingFace)
	if len(lines) == 0 {
		return
	}
	sw := streamWriterFromContext(ctx)
	_ = sw.WriteLine("")
	_ = sw.WriteLine(BoldHeading(sw.Sty, resolveDetailIndent+resolvedModelSummaryTitle))
	_ = sw.WriteLine("")
	for _, line := range lines {
		_ = sw.WriteLine(line)
	}
	_ = sw.WriteLine("")
}

func resolvedModelSummaryLines(hf *common.ModelSourceHuggingFace) []string {
	if hf == nil {
		return nil
	}
	var lines []string
	if hf.UsedStorageBytes > 0 {
		lines = append(lines, modelSummaryLine("Repository size:", formatResolveSizeBytes(hf.UsedStorageBytes)))
	}
	if n := hf.SafetensorsParameterTotal; n > 0 {
		if label := formatParameterCount(n); label != "" {
			lines = append(lines, modelSummaryLine("Parameters:", label))
		}
	}
	if dtypeLabel := formatParameterDtypes(hf.SafetensorsParametersByDtype); dtypeLabel != "" {
		lines = append(lines, modelSummaryLine("Parameter dtype:", dtypeLabel))
	}
	if hf.EstimatedWeightBytes > 0 {
		lines = append(lines, modelSummaryLine("Estimated weight size:", formatResolveSizeBytes(hf.EstimatedWeightBytes)))
	}
	if hf.PipelineTag != "" {
		lines = append(lines, modelSummaryLine("Pipeline:", hf.PipelineTag))
	}
	if hf.LibraryName != "" {
		lines = append(lines, modelSummaryLine("Library:", hf.LibraryName))
	}
	return lines
}

func modelSummaryLine(label, value string) string {
	return resolveDetailIndent + fmt.Sprintf("%-*s %s", resolveModelSummaryLabelWidth, label, value)
}

func formatResolveSizeBytes(bytes int64) string {
	const (
		gibibyte = 1024 * 1024 * 1024
		mebibyte = 1024 * 1024
		kibibyte = 1024
	)
	switch {
	case bytes >= gibibyte:
		return fmt.Sprintf("%.1f GiB", float64(bytes)/float64(gibibyte))
	case bytes >= mebibyte:
		return fmt.Sprintf("%.1f MiB", float64(bytes)/float64(mebibyte))
	case bytes >= kibibyte:
		return fmt.Sprintf("%.1f KiB", float64(bytes)/float64(kibibyte))
	default:
		return fmt.Sprintf("%d B", bytes)
	}
}

func formatParameterCount(n int64) string {
	if n <= 0 {
		return ""
	}
	switch {
	case n >= 1_000_000_000:
		return fmt.Sprintf("%.3fB", float64(n)/1_000_000_000)
	case n >= 1_000_000:
		return fmt.Sprintf("%.1fM", float64(n)/1_000_000)
	case n >= 1_000:
		return fmt.Sprintf("%.1fK", float64(n)/1_000)
	default:
		return fmt.Sprintf("%d", n)
	}
}

func formatParameterDtypes(byDtype map[string]int64) string {
	if len(byDtype) == 0 {
		return ""
	}
	keys := make([]string, 0, len(byDtype))
	for k, count := range byDtype {
		if count > 0 {
			keys = append(keys, k)
		}
	}
	if len(keys) == 0 {
		return ""
	}
	sort.Strings(keys)
	return strings.Join(keys, ", ")
}
