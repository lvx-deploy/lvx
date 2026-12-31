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

package image

import (
	"github.com/spf13/cobra"

	"lvx-deploy/internal/clioutput"
	"lvx-deploy/internal/command"
	"lvx-deploy/internal/flags"
	"lvx-deploy/internal/types/common"
	"lvx-deploy/internal/types/plan"
)

type Handler struct{}

var (
	_ command.AddPostMessageProvider[plan.Image, *ImageAddOptions]   = (*Handler)(nil)
	_ command.EditPostMessageProvider[plan.Image, *ImageEditOptions] = (*Handler)(nil)
	_ command.AddConfirmProvider[plan.Image, *ImageAddOptions]       = (*Handler)(nil)
	_ command.EditConfirmProvider[plan.Image, *ImageEditOptions]     = (*Handler)(nil)
	_ command.DuplicateAddConfirmProvider[plan.Image]                = (*Handler)(nil)
)

func (h *Handler) ComponentKind() common.ComponentKind {
	return common.ComponentKindImage
}

func (h *Handler) CommandShort() string {
	return "Define inference images (model + runtime + instance) built to launch images"
}

func (h *Handler) CommandLong() string {
	return `An image bundles a model source, inference runtime, and instance shape. Build workers produce a launch image during deploy.

Primary path: "lvx image add <model-ref> …" then "lvx service add" referencing that image.

--runtime selects the vLLM version for your model. Omit it or use vllm for the recommended default ` + clioutput.FormatRuntimeResolveLabel("vllm") + `. Use vllm@latest for the latest stable release or vllm@<version> for a specific release. LVX Deploy pins the selected container digest when the image is added. Choose a Hugging Face text-generation model compatible with that runtime.

Omit --instance-type to use g5.xlarge when the project region offers it. Otherwise LVX Deploy uses the closest eligible single-NVIDIA-GPU x86_64 type that region offers. Pass --instance-type to choose another eligible instance for your model and budget. A close match is selected with a notice. A much larger GPU asks before it is written, and --yes does not accept that jump. An instance type the region does not offer fails the command when EC2 can be asked.

Use --runtime-arg name=value or --runtime-arg name for a switch. Repeat for each option.
Example usage is --runtime-arg max-model-len=8192 --runtime-arg max-num-seqs=128.
Values are stored in the project and checked by the runtime during a billable build. Never pass secrets.
Use --remove-runtime-arg name to restore the runtime default or skip a catalog setting on add.
Only reviewed automatic Community fixes apply without confirmation.

On add and edit, --verbose prints HTTP request lines plus resolved model and runtime summaries after each resolve step; --debug prints the raw response bodies.

The add, edit, delete and restore commands update lvx-plan.yaml. Run lvx plan and lvx deploy to build and apply.

Use lvx image diagnose <ref> to prepare a troubleshooting prompt from a recorded failure. Use lvx ic contribute <id> to preview a saved fix for the Community catalog. Both commands read local files and send nothing.`
}

func (h *Handler) CommandName() string {
	return "image"
}

func (h *Handler) FlagValidator() command.FlagValidator[*ImageAddOptions, *ImageEditOptions] {
	return &flagValidator{}
}

func (h *Handler) Adder() command.TypedAdder[plan.Image, *ImageAddOptions] {
	a := &adder{}
	return command.TypedAdder[plan.Image, *ImageAddOptions]{Create: a.AddNew, Validate: a.ValidateCanAdd}
}

func (h *Handler) Updater() command.TypedUpdater[plan.Image, *ImageEditOptions] {
	u := &updater{}
	return command.TypedUpdater[plan.Image, *ImageEditOptions]{Update: u.UpdateComponent, Validate: u.ValidateCanUpdate}
}

func (h *Handler) Deleter() command.TypedDeleter[plan.Image] {
	d := &deleter{}
	return command.TypedDeleter[plan.Image]{Check: d.CanDelete}
}

func (h *Handler) ConfigureRefPositionalArgs(cmd *cobra.Command) {
	cmd.Use = cmd.Use + " <ref>"
	cmd.Args = cobra.ExactArgs(1)
}

func (h *Handler) BindEditFlags(cmd *cobra.Command, opts *ImageEditOptions) error {
	editOpts := opts
	if cmd.Flags().Changed(flags.Name) {
		val, _ := cmd.Flags().GetString(flags.Name)
		editOpts.Name = &val
	}
	if cmd.Flags().Changed(flags.Desc) {
		val, _ := cmd.Flags().GetString(flags.Desc)
		editOpts.Desc = &val
	}
	if cmd.Flags().Changed(flags.ServiceModel) {
		editOpts.ModelSet = true
		val, _ := cmd.Flags().GetString(flags.ServiceModel)
		editOpts.Model = val
	}
	if cmd.Flags().Changed(flags.ServiceRuntime) {
		editOpts.RuntimeSet = true
		val, _ := cmd.Flags().GetString(flags.ServiceRuntime)
		editOpts.Runtime = val
	}
	if cmd.Flags().Changed(flags.ImageInstanceType) {
		editOpts.InstanceTypeSet = true
		val, _ := cmd.Flags().GetString(flags.ImageInstanceType)
		editOpts.InstanceType = val
	}
	return nil
}

func (h *Handler) BindAddFlags(cmd *cobra.Command, opts *ImageAddOptions) error {
	return nil
}

// ConfigurePositionalArgs configures the add command to accept the model ref as a positional argument.
func (h *Handler) ConfigurePositionalArgs(cmd *cobra.Command) {
	cmd.Use = cmd.Use + " <model-ref>"
	cmd.Args = cobra.ExactArgs(1)
}

// CapturePositionalArgs captures the model ref from the first positional argument.
func (h *Handler) CapturePositionalArgs(args []string, opts *ImageAddOptions) {
	if len(args) > 0 {
		opts.Model = args[0]
	}
}

func (h *Handler) CreateAddOptions() *ImageAddOptions {
	return &ImageAddOptions{}
}

func (h *Handler) RegisterAddFlags(cmd *cobra.Command, opts *ImageAddOptions) {
	registrar := &flagRegistrar{}
	registrar.RegisterAddFlags(cmd, opts)
}

func (h *Handler) CreateEditOptions() *ImageEditOptions {
	return &ImageEditOptions{}
}

func (h *Handler) RegisterEditFlags(cmd *cobra.Command, opts *ImageEditOptions) {
	registrar := &flagRegistrar{}
	registrar.RegisterEditFlags(cmd, opts)
}
