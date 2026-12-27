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
	"os"
	"strings"

	"lvx-deploy/internal/catalog"
	"lvx-deploy/internal/clioutput/styles"
)

const defaultRuntimeID = "vllm"

func resolveStyles() *styles.Styles {
	return styles.New(styles.DetectEnabled())
}

func streamWriterFromContext(ctx context.Context) StreamWriter {
	if s := SessionFromContext(ctx); s != nil {
		return NewStreamWriterFromSession(s)
	}
	return NewStreamWriter(os.Stdout, resolveStyles())
}

// FormatModelResolveLabel returns the user-facing model ref for resolve progress output.
func FormatModelResolveLabel(ref string) string {
	return strings.TrimSpace(ref)
}

// FormatRuntimeResolveLabel returns the user-facing runtime ref for resolve progress output.
// Bare catalog refs show the exact catalog default tag; tagged refs use "@".
func FormatRuntimeResolveLabel(ref string) string {
	ref = strings.TrimSpace(ref)
	if ref == "" {
		ref = defaultRuntimeID
	}

	runtimeID := ref
	tag := ""
	if i := strings.Index(ref, ":"); i >= 0 {
		runtimeID = ref[:i]
		tag = ref[i+1:]
	}
	if tag == "" {
		if defaultTag, ok := catalog.RuntimeDefaultTag(runtimeID); ok {
			return runtimeID + "@" + defaultTag
		}
		return runtimeID + "@latest"
	}
	return runtimeID + "@" + tag
}

// PrintLatestRuntimeSelection reports the concrete release selected by the alias.
func PrintLatestRuntimeSelection(ctx context.Context, runtimeID, tag string) {
	sw := streamWriterFromContext(ctx)
	_ = sw.WriteLine(StatusLine(sw.Sty, CheckboxInfo, fmt.Sprintf("Selected %s@%s from latest stable; container digest pinned", runtimeID, tag)))
}

// PrintResolvingModel prints a progress line before HuggingFace model resolution.
func PrintResolvingModel(ctx context.Context, ref string) {
	sw := streamWriterFromContext(ctx)
	text := fmt.Sprintf("Resolving model %s%s", FormatModelResolveLabel(ref), ProgressEllipsis)
	line := text
	if !ResolveVerbose(ctx) && !ResolveDebug(ctx) {
		line = ActivityLine(sw.Sty, text)
	}
	_ = sw.WriteLine(line)
}

// PrintResolvingRuntime prints a progress line before catalog runtime resolution.
func PrintResolvingRuntime(ctx context.Context, ref string) {
	sw := streamWriterFromContext(ctx)
	text := fmt.Sprintf("Resolving runtime %s%s", FormatRuntimeResolveLabel(ref), ProgressEllipsis)
	line := text
	if !ResolveVerbose(ctx) && !ResolveDebug(ctx) {
		line = ActivityLine(sw.Sty, text)
	}
	_ = sw.WriteLine(line)
}

// PrintCreatingModel prints a progress line while creating a model asset.
func PrintCreatingModel(ctx context.Context) {
	sw := streamWriterFromContext(ctx)
	line := ActivityLine(sw.Sty, "Creating model asset"+ProgressEllipsis)
	_ = sw.WriteLine(line)
}

// PrintUsingExistingModel prints a one-line notice that an existing model was reused.
func PrintUsingExistingModel(ctx context.Context, label string) {
	sw := streamWriterFromContext(ctx)
	line := InfoLine(sw.Sty, fmt.Sprintf("Using existing model %s", label))
	_ = sw.WriteLine(line)
}

type availabilityActivityKey struct{}

// ContextWithAvailabilityActivity sends the EC2 availability activity line to note
// instead of writing it immediately. Use this after a compact header is already on screen.
func ContextWithAvailabilityActivity(ctx context.Context, note func(string)) context.Context {
	if note == nil {
		return ctx
	}
	return context.WithValue(ctx, availabilityActivityKey{}, note)
}

// PrintFetchingRegionAvailability prints a muted progress line before the EC2
// instance-type offerings call for the project region.
func PrintFetchingRegionAvailability(ctx context.Context, region string) {
	if strings.TrimSpace(region) == "" {
		return
	}
	text := FetchingEC2AvailabilityLine(region)
	if note, ok := ctx.Value(availabilityActivityKey{}).(func(string)); ok && note != nil {
		note(text)
		return
	}
	sw := streamWriterFromContext(ctx)
	_ = sw.WriteLine(ActivityLine(sw.Sty, text))
}

// PrintUsingRegionInstanceType prints a one-line notice that image add selected
// another GPU because the default is not offered in the region. chosenDetail and
// fallbackDetail are hardware labels such as "1× T4, 16 GiB".
func PrintUsingRegionInstanceType(ctx context.Context, chosen, chosenDetail, fallback, fallbackDetail, region string) {
	sw := streamWriterFromContext(ctx)
	text := fmt.Sprintf("Using %s%s because %s%s is not offered in %s",
		chosen, hardwareParen(chosenDetail),
		fallback, hardwareParen(fallbackDetail),
		region)
	_ = sw.WriteLine(StatusLine(sw.Sty, CheckboxInfo, text))
}

func hardwareParen(detail string) string {
	detail = strings.TrimSpace(detail)
	if detail == "" {
		return ""
	}
	return " (" + detail + ")"
}

// PrintRegionAvailabilityUnchecked prints a one-line notice that EC2 was not asked
// which instance types the project region offers.
func PrintRegionAvailabilityUnchecked(ctx context.Context, region, instanceType string) {
	sw := streamWriterFromContext(ctx)
	text := fmt.Sprintf("Region availability was not checked; using %s", instanceType)
	if strings.TrimSpace(region) != "" {
		text = fmt.Sprintf("Region availability was not checked in %s; using %s", region, instanceType)
	}
	_ = sw.WriteLine(StatusLine(sw.Sty, CheckboxInfo, text))
}
