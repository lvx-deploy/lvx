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

package cmd

import (
	"context"
	"fmt"
	"strings"

	"github.com/spf13/cobra"

	"lvx-deploy/internal/catalog"
	"lvx-deploy/internal/clioutput"
	"lvx-deploy/internal/inferencefix"
	"lvx-deploy/internal/repository"
)

func newInferenceConfigCommand() *cobra.Command {
	root := &cobra.Command{
		Use: "inference-config", Aliases: []string{"ic"},
		Short:   "Inspect the Community catalog and manage local image build fixes",
		Example: "  lvx ic list\n  lvx ic show <id>",
	}
	root.AddCommand(&cobra.Command{
		Use: "list", Short: "List Community and Local inference configurations", Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			ctx := cmd.Context()
			var rows [][]string
			for _, e := range inferenceEntries(ctx) {
				rows = append(rows, []string{e.source, e.kind, e.id, e.model, e.runtime, e.summary})
			}
			return clioutput.FromContext(ctx).WriteTable([]string{"Source", "Type", "ID", "Model", "Runtime", "Configuration"}, rows)
		},
	})
	root.AddCommand(&cobra.Command{
		Use: "update", Short: "Refresh the signed Community build fixes now", Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error { return inferencefix.UpdateCommunity(cmd.Context()) },
	})
	for _, action := range []struct{ name, description string }{
		{"show", "Print a model rule or build fix as YAML"},
		{"contribute", "Preview a draft for contributing a local fix to the Community catalog"},
		{"remove", "Forget a local fix for future images"},
	} {
		root.AddCommand(&cobra.Command{
			Use: action.name + " <id>", Short: action.description, Args: cobra.ExactArgs(1),
			RunE: func(cmd *cobra.Command, args []string) error {
				return inspectInferenceConfig(cmd.Context(), action.name, args[0])
			},
		})
	}
	return root
}

func inspectInferenceConfig(ctx context.Context, action, id string) error {
	for _, e := range inferenceEntries(ctx) {
		if e.id != id {
			continue
		}
		if action == "show" {
			data, err := repository.MarshalYAML(e.config)
			if err != nil {
				return err
			}
			return clioutput.FromContext(ctx).Write(string(data))
		}
		local, ok := e.config.(inferencefix.Fix)
		if !ok {
			return fmt.Errorf("configuration %q in the Community catalog is read-only. Only local fixes can be removed or contributed", id)
		}
		if action == "contribute" {
			return inferencefix.Preview(ctx, local)
		}
		if err := inferencefix.Remove(id); err != nil {
			return err
		}
		clioutput.InfoNotice(ctx, "Removed local fix %s. Existing images are unchanged.", id)
		return nil
	}
	return fmt.Errorf("inference configuration %q not found. Run lvx ic list", id)
}

type inferenceEntry struct {
	source, kind, id, model, runtime, summary string
	config                                    any
}

func inferenceEntries(ctx context.Context) []inferenceEntry {
	var entries []inferenceEntry
	for _, r := range catalog.ModelRules() {
		settings := []string{"Text only"}
		if r.Parser != "" {
			settings = append(settings, r.Parser+" parser")
		}
		runtime := r.Runtime + "@" + r.Version
		entries = append(entries, inferenceEntry{
			source: "Community", kind: "Model rule", id: r.ID, model: r.Name, runtime: runtime,
			summary: strings.Join(settings, " • "), config: r,
		})
	}
	for _, fix := range inferencefix.CommunityEntries() {
		f := inferencefix.Fix(fix.InferenceConfig)
		entry := fixEntry(f)
		entry.id = fix.ID
		entry.source = "Community"
		entry.config = fix
		entries = append(entries, entry)
	}
	local, err := inferencefix.List()
	if err != nil {
		clioutput.WarnNotice(ctx, "Skipping local inference fixes. %v", err)
	}
	for _, f := range local {
		entry := fixEntry(f)
		entry.source, entry.id, entry.config = "Local", f.ID(), f
		entries = append(entries, entry)
	}
	return entries
}

func fixEntry(f inferencefix.Fix) inferenceEntry {
	kind := "Build fix"
	if f.Unclassified() {
		kind = "Unclassified retry"
	}
	return inferenceEntry{
		kind: kind, model: f.RepoID,
		runtime: string(f.Runtime) + "@" + strings.TrimPrefix(f.Tag, "v"),
		summary: fmt.Sprintf("%s • %s (%s)", f.InstanceType, f.Change(), f.Mode()),
	}
}
