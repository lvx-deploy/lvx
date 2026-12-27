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
	"encoding/json"
	"strings"

	"lvx-deploy/internal/domain/registry"
)

type resolveVerboseKey struct{}

type resolveDebugKey struct{}

const resolveDetailIndent = "  "

const (
	resolvedModelSummaryTitle   = "Resolved model summary"
	resolvedRuntimeSummaryTitle = "Resolved runtime summary"
)

// WithResolveVerbose stores whether resolve should print summaries and request lines.
func WithResolveVerbose(ctx context.Context, verbose bool) context.Context {
	if !verbose {
		return ctx
	}
	return context.WithValue(ctx, resolveVerboseKey{}, true)
}

// ResolveVerbose reports whether resolve verbose summaries are enabled on ctx.
func ResolveVerbose(ctx context.Context) bool {
	if ctx == nil {
		return false
	}
	v, _ := ctx.Value(resolveVerboseKey{}).(bool)
	return v
}

// WithResolveDebug stores whether resolve should print raw HTTP response bodies.
func WithResolveDebug(ctx context.Context, debug bool) context.Context {
	if !debug {
		return ctx
	}
	return context.WithValue(ctx, resolveDebugKey{}, true)
}

// ResolveDebug reports whether resolve debug wire dumps are enabled on ctx.
func ResolveDebug(ctx context.Context) bool {
	if ctx == nil {
		return false
	}
	v, _ := ctx.Value(resolveDebugKey{}).(bool)
	return v
}

func resolveShowRequestLines(ctx context.Context) bool {
	return ResolveVerbose(ctx) || ResolveDebug(ctx)
}

// PrintResolvedModelDetail prints the Hugging Face GET URL when -v or --debug is enabled; raw JSON only with --debug.
func PrintResolvedModelDetail(ctx context.Context, requestURL string, raw []byte) {
	showLines := resolveShowRequestLines(ctx)
	showBody := ResolveDebug(ctx)
	if !showLines && !showBody {
		return
	}
	if strings.TrimSpace(requestURL) == "" && len(raw) == 0 {
		return
	}
	if showLines && strings.TrimSpace(requestURL) != "" {
		printResolveVerboseRequestLines(ctx, []string{"GET " + strings.TrimSpace(requestURL)})
	}
	if showBody && len(raw) > 0 {
		printResolveDebugBlock(ctx, raw, true)
	}
}

// PrintResolvedRuntimeDetail prints registry request lines (-v/--debug) and per-hop bodies (--debug).
func PrintResolvedRuntimeDetail(ctx context.Context, requestURLs []string, wire []registry.WireExchange) {
	if !resolveShowRequestLines(ctx) && !ResolveDebug(ctx) {
		return
	}
	if ResolveDebug(ctx) && len(wire) > 0 {
		printRuntimeWireExchanges(ctx, wire)
		return
	}
	printResolveVerboseRequestLines(ctx, requestURLs)
}

func printRuntimeWireExchanges(ctx context.Context, wire []registry.WireExchange) {
	if !ResolveDebug(ctx) || len(wire) == 0 {
		return
	}
	sw := streamWriterFromContext(ctx)
	for i, ex := range wire {
		line := strings.TrimSpace(ex.RequestLine)
		if line == "" {
			continue
		}
		if i == 0 {
			_ = sw.WriteLine("")
		}
		_ = sw.WriteLine(resolveDetailIndent + line)
		if len(ex.Body) > 0 {
			printResolveDebugBlock(ctx, ex.Body, i < len(wire)-1)
		}
	}
}

func printResolveVerboseRequestLines(ctx context.Context, lines []string) {
	if !resolveShowRequestLines(ctx) {
		return
	}
	var printed bool
	sw := streamWriterFromContext(ctx)
	for _, line := range lines {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		if !printed {
			_ = sw.WriteLine("")
			printed = true
		}
		_ = sw.WriteLine(resolveDetailIndent + line)
	}
}

func printResolveDebugBlock(ctx context.Context, body []byte, trailingBlank bool) {
	if !ResolveDebug(ctx) {
		return
	}
	var generic any
	if err := json.Unmarshal(body, &generic); err == nil {
		if pretty, err := json.MarshalIndent(generic, "", "  "); err == nil {
			body = pretty
		}
	}
	sw := streamWriterFromContext(ctx)
	_ = sw.WriteLine("")
	for _, line := range strings.Split(strings.TrimSuffix(string(body), "\n"), "\n") {
		if line == "" {
			continue
		}
		_ = sw.WriteLine(resolveDetailIndent + line)
	}
	if trailingBlank {
		_ = sw.WriteLine("")
	}
}
