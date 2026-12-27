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

package model

import (
	"lvx-deploy/internal/command"
	"lvx-deploy/internal/flags"
	"lvx-deploy/internal/types/common"
	"lvx-deploy/internal/types/plan"

	"github.com/spf13/cobra"
)

type Handler struct{}

var (
	_ command.DuplicateAddConfirmProvider[plan.Model]                = (*Handler)(nil)
	_ command.AddPostMessageProvider[plan.Model, *ModelAddOptions]   = (*Handler)(nil)
	_ command.EditPostMessageProvider[plan.Model, *ModelEditOptions] = (*Handler)(nil)
)

func (h *Handler) ComponentKind() common.ComponentKind {
	return common.ComponentKindModel
}

func (h *Handler) CommandShort() string {
	return "Manage reusable model assets (optional staging)"
}

func (h *Handler) CommandLong() string {
	return `Models are reusable assets. Explicit staging copies remote weights to project storage before image build.

Most workflows use "lvx image add" with a Hugging Face model id directly without a separate model component.

On add and edit, LVX resolves Hugging Face refs before writing the plan. Use --verbose for resolved-model summaries and request URLs; use --debug for raw Hugging Face API response bodies.`
}

func (h *Handler) FlagValidator() command.FlagValidator[*ModelAddOptions, *ModelEditOptions] {
	return &flagValidator{}
}

func (h *Handler) Adder() command.TypedAdder[plan.Model, *ModelAddOptions] {
	a := &adder{}
	return command.TypedAdder[plan.Model, *ModelAddOptions]{Create: a.AddNew, Validate: a.ValidateCanAdd}
}

func (h *Handler) Updater() command.TypedUpdater[plan.Model, *ModelEditOptions] {
	u := &updater{}
	return command.TypedUpdater[plan.Model, *ModelEditOptions]{Update: u.UpdateComponent, Validate: u.ValidateCanUpdate}
}

func (h *Handler) Deleter() command.TypedDeleter[plan.Model] {
	d := &deleter{}
	return command.TypedDeleter[plan.Model]{Check: d.CanDelete}
}

// ConfigureRefPositionalArgs configures edit/delete/describe commands to accept ID/name as positional arg.
func (h *Handler) ConfigureRefPositionalArgs(cmd *cobra.Command) {
	cmd.Use = cmd.Use + " <ref>"
	cmd.Args = cobra.ExactArgs(1)
}

// ConfigurePositionalArgs configures the add command to accept the HF source as a positional argument.
func (h *Handler) ConfigurePositionalArgs(cmd *cobra.Command) {
	cmd.Use = cmd.Use + " <source>"
	cmd.Args = cobra.ExactArgs(1)
}

// CapturePositionalArgs captures the HF source from the first positional argument into add options.
func (h *Handler) CapturePositionalArgs(args []string, opts *ModelAddOptions) {
	if len(args) > 0 {
		opts.Ref = args[0]
	}
}

// BindEditFlags binds Name and Desc pointers based on whether the user provided them.
func (h *Handler) BindEditFlags(cmd *cobra.Command, opts *ModelEditOptions) error {
	editOpts := opts

	if cmd.Flags().Changed(flags.Name) {
		val, _ := cmd.Flags().GetString(flags.Name)
		editOpts.Name = &val
	}

	if cmd.Flags().Changed(flags.Desc) {
		val, _ := cmd.Flags().GetString(flags.Desc)
		editOpts.Desc = &val
	}

	if cmd.Flags().Changed(flags.ModelRef) {
		editOpts.SourceRefSet = true
	}

	return nil
}

// BindAddFlags is required by the FlagBinder interface.
func (h *Handler) BindAddFlags(cmd *cobra.Command, opts *ModelAddOptions) error {
	return nil
}

func (h *Handler) CreateAddOptions() *ModelAddOptions {
	return &ModelAddOptions{}
}

func (h *Handler) RegisterAddFlags(cmd *cobra.Command, opts *ModelAddOptions) {
	registrar := &flagRegistrar{}
	registrar.RegisterAddFlags(cmd, opts)
}

func (h *Handler) CreateEditOptions() *ModelEditOptions {
	return &ModelEditOptions{}
}

func (h *Handler) RegisterEditFlags(cmd *cobra.Command, opts *ModelEditOptions) {
	registrar := &flagRegistrar{}
	registrar.RegisterEditFlags(cmd, opts)
}
