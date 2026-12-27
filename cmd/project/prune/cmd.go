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

package prune

import (
	"lvx-deploy/internal/flags"

	"github.com/spf13/cobra"
)

type pruneOptions struct {
	componentID string
	yes         bool
}

func NewCommand() *cobra.Command {
	opts := &pruneOptions{}
	cmd := &cobra.Command{
		Use:   "prune",
		Short: "Delete orphaned LVX Deploy-managed cloud resources",
		Long:  "Delete LVX Deploy-managed cloud resources that no longer map to components in lvx-state.yaml. Run \"lvx project audit\" first to review orphans.",
		RunE: func(cmd *cobra.Command, _ []string) error {
			return runPrune(cmd.Context(), opts)
		},
		SilenceUsage: true,
	}
	cmd.Flags().StringVar(&opts.componentID, flags.ComponentID, "", flags.ComponentIDDesc)
	cmd.Flags().BoolVarP(&opts.yes, flags.Yes, flags.YesShort, false, flags.YesDesc)
	return cmd
}
