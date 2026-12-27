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

package command

import (
	"lvx-deploy/internal/flags"

	"github.com/spf13/cobra"
)

// addCommand creates the 'add' subcommand.
// It registers flags based on the component's add options struct,
// validates input, creates the component, and writes the plan.
func (cs *CommandSet[T, A, E]) addCommand() *cobra.Command {
	opts := cs.handler.CreateAddOptions()

	label := cs.componentLabel()
	cmd := &cobra.Command{
		Use:   "add",
		Short: addSubcommandShort(label),
		Long:  PlanMutateLong(),
		PreRunE: func(cmd *cobra.Command, args []string) error {
			cs.handler.CapturePositionalArgs(args, opts)
			if err := cs.handler.BindAddFlags(cmd, opts); err != nil {
				return err
			}
			return cs.preRunAdd(cmd.Context(), opts)
		},
		RunE: func(cmd *cobra.Command, _ []string) error { return cs.executeAdd(cmd.Context(), opts) },
		// SilenceErrors: false,
		SilenceUsage: true,
	}

	cs.registerAddFlags(cmd, opts)

	cs.handler.ConfigurePositionalArgs(cmd)

	return cmd
}

// editCommand creates the 'edit' subcommand.
// It finds an existing component, updates it, and writes the plan.
func (cs *CommandSet[T, A, E]) editCommand() *cobra.Command {
	opts := cs.handler.CreateEditOptions()

	label := cs.componentLabel()
	cmd := &cobra.Command{
		Use:   "edit",
		Short: editSubcommandShort(label),
		Long:  PlanMutateLong(),
		PreRunE: func(c *cobra.Command, args []string) error {
			captureRef(args, opts)

			// Bind flags if the handler supports it
			if err := cs.handler.BindEditFlags(c, opts); err != nil {
				return err
			}

			return cs.preRunEdit(c.Context(), opts)
		},
		RunE: func(c *cobra.Command, _ []string) error {
			return cs.executeEdit(c.Context(), opts)
		},
		SilenceErrors: false,
		SilenceUsage:  true,
	}

	cs.registerEditFlags(cmd, opts)

	cs.handler.ConfigureRefPositionalArgs(cmd)

	return cmd
}

// deleteCommand creates the 'delete' subcommand.
// It checks for dependencies, confirms deletion, and updates the plan.
func (cs *CommandSet[T, A, E]) deleteCommand() *cobra.Command {
	opts := &BaseDeleteOptions{}

	label := cs.componentLabel()
	cmd := &cobra.Command{
		Use:   "delete",
		Short: deleteSubcommandShort(label),
		Long:  PlanDeleteLong(),
		PreRunE: func(cmd *cobra.Command, args []string) error {
			captureRef(args, opts)

			return cs.preRunDelete(cmd.Context(), opts)
		},
		RunE:          func(cmd *cobra.Command, _ []string) error { return cs.executeDelete(cmd.Context(), opts) },
		SilenceErrors: false,
		SilenceUsage:  true,
	}

	cmd.Flags().BoolVarP(&opts.Yes, flags.Yes, flags.YesShort, false, flags.YesDesc)
	if cs.supportsCascadeDelete() {
		cmd.Flags().BoolVar(&opts.Cascade, flags.Cascade, false, flags.CascadeDesc)
	}

	cs.handler.ConfigureRefPositionalArgs(cmd)

	return cmd
}

// restoreCommand creates the 'restore' subcommand.
// It clears on_deploy: DELETE for a deployed component that was planned for deletion.
func (cs *CommandSet[T, A, E]) restoreCommand() *cobra.Command {
	opts := &BaseRestoreOptions{}

	label := cs.componentLabel()
	cmd := &cobra.Command{
		Use:   "restore",
		Short: restoreSubcommandShort(label),
		Long:  PlanRestoreLong(),
		PreRunE: func(cmd *cobra.Command, args []string) error {
			captureRef(args, opts)

			return cs.preRunRestore(cmd.Context(), opts)
		},
		RunE:          func(cmd *cobra.Command, _ []string) error { return cs.executeRestore(cmd.Context(), opts) },
		SilenceErrors: false,
		SilenceUsage:  true,
	}

	cs.handler.ConfigureRefPositionalArgs(cmd)

	return cmd
}

// rotateCommand creates the 'rotate' subcommand.
func (cs *CommandSet[T, A, E]) rotateCommand() *cobra.Command {
	opts := &BaseRotateOptions{}

	cmd := &cobra.Command{
		Use:   "rotate",
		Short: "Rotate an API key secret",
		Long:  rotateSubcommandLong,
		PreRunE: func(cmd *cobra.Command, args []string) error {
			captureRef(args, opts)

			return cs.preRunRotate(cmd.Context(), opts)
		},
		RunE:          func(cmd *cobra.Command, _ []string) error { return cs.executeRotate(cmd.Context(), opts) },
		SilenceErrors: false,
		SilenceUsage:  true,
	}

	cs.handler.ConfigureRefPositionalArgs(cmd)

	return cmd
}

func captureRef(args []string, opts interface{ SetComponentRef(string) }) {
	if len(args) > 0 {
		opts.SetComponentRef(args[0])
	}
}
