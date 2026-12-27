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

package service

import (
	"lvx-deploy/internal/command"
	"lvx-deploy/internal/defaults"
	"lvx-deploy/internal/flags"
	"lvx-deploy/internal/types"
	"lvx-deploy/internal/types/common"

	"github.com/spf13/cobra"
)

type Handler struct{}

var (
	_ command.AddPostMessageProvider[types.Service, *ServiceAddOptions]   = (*Handler)(nil)
	_ command.EditPostMessageProvider[types.Service, *ServiceEditOptions] = (*Handler)(nil)
	_ command.AddConfirmProvider[types.Service, *ServiceAddOptions]       = (*Handler)(nil)
	_ command.EditConfirmProvider[types.Service, *ServiceEditOptions]     = (*Handler)(nil)
)

func (h *Handler) ComponentKind() common.ComponentKind {
	return common.ComponentKindService
}

// PlanAdapter keeps service selection and plan mutations typed.
func (h *Handler) PlanAdapter() command.TypedPlanAdapter[types.Service] {
	return command.TypedPlanAdapter[types.Service]{
		RequiresDeploy: command.ServiceEditRequiresDeploy,
		Kind:           string(common.ComponentKindService),
		Collection:     func(project *types.Project) *[]types.Service { return &project.Services },
		ID:             func(service types.Service) string { return service.ID },
		Name:           func(service types.Service) string { return service.Plan.Name },
		Action:         func(service types.Service) common.Action { return service.OnDeploy },
		SetAction:      func(service *types.Service, action common.Action) { service.OnDeploy = action },
		Deployed: func(project *types.Project, id string) bool {
			for _, service := range project.Services {
				if service.ID == id && service.State.Status != "" {
					return true
				}
			}
			return false
		},
	}
}

func (h *Handler) CommandShort() string {
	return "Manage autoscaling inference services"
}

func (h *Handler) CommandLong() string {
	return `A service runs inference from a built image (image_id). Instances thin-boot from the launch image; model acquisition and image build run at project level during deploy.

In-place updates are mostly scaling (min/max). Set min and max to 0 to scale a service to zero instances. Runtime or model changes usually require a new image and service.
See ` + defaults.DocsURL + `/02-deployment/10-scaling-services/#scaling-down

--instance-type sets the EC2 instance type for the service fleet. v0.1 requires one NVIDIA GPU and x86_64. The default is g5.xlarge when offered in the project region; otherwise LVX Deploy selects the closest eligible type. Choose another eligible instance to match your model, traffic, and budget.

Usage logging is enabled by default: the lvx-auth sidecar writes one structured event per inference request (status, latency, token counts, API key ID - never prompts, responses, or credentials) to a CloudWatch log group in your account. Use --usage-logging=false to disable it and --usage-log-retention to change retention (default 7 days).`
}

func (h *Handler) FlagValidator() command.FlagValidator[*ServiceAddOptions, *ServiceEditOptions] {
	return &flagValidator{}
}

func (h *Handler) Adder() command.TypedAdder[types.Service, *ServiceAddOptions] {
	a := &adder{}
	return command.TypedAdder[types.Service, *ServiceAddOptions]{Create: a.AddNew, Validate: a.ValidateCanAdd}
}

func (h *Handler) Updater() command.TypedUpdater[types.Service, *ServiceEditOptions] {
	u := &updater{}
	return command.TypedUpdater[types.Service, *ServiceEditOptions]{Update: u.UpdateComponent, Validate: u.ValidateCanUpdate}
}

func (h *Handler) Deleter() command.TypedDeleter[types.Service] {
	d := &deleter{}
	return command.TypedDeleter[types.Service]{Check: d.CanDelete}
}

// ConfigurePositionalArgs configures the add command to accept an image ID or name.
func (h *Handler) ConfigurePositionalArgs(cmd *cobra.Command) {
	cmd.Use = cmd.Use + " <image>"
	cmd.Args = cobra.ExactArgs(1)
}

// CapturePositionalArgs captures the image ref from the first positional argument.
func (h *Handler) CapturePositionalArgs(args []string, opts *ServiceAddOptions) {
	if len(args) > 0 {
		opts.Image = args[0]
	}
}

// ConfigureRefPositionalArgs configures edit/delete/describe commands to accept ID/name as positional arg.
func (h *Handler) ConfigureRefPositionalArgs(cmd *cobra.Command) {
	cmd.Use = cmd.Use + " <ref>"
	cmd.Args = cobra.ExactArgs(1)
}

// BindEditFlags handles post-parse binding for edit flags.
// It binds Name and Desc only if the user explicitly provided them.
func (h *Handler) BindEditFlags(cmd *cobra.Command, opts *ServiceEditOptions) error {
	editOpts := opts

	if cmd.Flags().Changed(flags.Name) {
		val, _ := cmd.Flags().GetString(flags.Name)
		editOpts.Name = &val
	}

	if cmd.Flags().Changed(flags.Desc) {
		val, _ := cmd.Flags().GetString(flags.Desc)
		editOpts.Desc = &val
	}

	if cmd.Flags().Changed(flags.ServiceImage) {
		editOpts.ImageSet = true
		val, _ := cmd.Flags().GetString(flags.ServiceImage)
		editOpts.Image = val
	}

	if cmd.Flags().Changed(flags.ServiceInstanceType) {
		editOpts.InstanceTypeSet = true
		val, _ := cmd.Flags().GetString(flags.ServiceInstanceType)
		editOpts.InstanceType = val
	}

	if cmd.Flags().Changed(flags.ServiceMinInstances) {
		val, _ := cmd.Flags().GetInt(flags.ServiceMinInstances)
		editOpts.MinInstances = &val
	}

	if cmd.Flags().Changed(flags.ServiceMaxInstances) {
		val, _ := cmd.Flags().GetInt(flags.ServiceMaxInstances)
		editOpts.MaxInstances = &val
	}

	if cmd.Flags().Changed(flags.ServiceConcurrencyTarget) {
		val, _ := cmd.Flags().GetFloat64(flags.ServiceConcurrencyTarget)
		editOpts.ConcurrencyTarget = &val
	}

	if cmd.Flags().Changed(flags.ServiceUsageLogging) {
		val, _ := cmd.Flags().GetBool(flags.ServiceUsageLogging)
		editOpts.UsageLogging = &val
	}

	if cmd.Flags().Changed(flags.ServiceUsageLogRetention) {
		val, _ := cmd.Flags().GetInt(flags.ServiceUsageLogRetention)
		editOpts.UsageLogRetention = &val
	}

	return nil
}

// BindAddFlags records which optional usage logging flags were explicitly provided.
func (h *Handler) BindAddFlags(cmd *cobra.Command, opts *ServiceAddOptions) error {
	addOpts := opts
	if cmd.Flags().Changed(flags.ServiceConcurrencyTarget) {
		val, _ := cmd.Flags().GetFloat64(flags.ServiceConcurrencyTarget)
		addOpts.ConcurrencyTarget = &val
	}
	if cmd.Flags().Changed(flags.ServiceUsageLogging) {
		val, _ := cmd.Flags().GetBool(flags.ServiceUsageLogging)
		addOpts.UsageLogging = &val
	}
	if cmd.Flags().Changed(flags.ServiceUsageLogRetention) {
		val, _ := cmd.Flags().GetInt(flags.ServiceUsageLogRetention)
		addOpts.UsageLogRetention = &val
	}
	return nil
}

func (h *Handler) CreateAddOptions() *ServiceAddOptions {
	return &ServiceAddOptions{}
}

func (h *Handler) RegisterAddFlags(cmd *cobra.Command, opts *ServiceAddOptions) {
	registrar := &flagRegistrar{}
	registrar.RegisterAddFlags(cmd, opts)
}

func (h *Handler) CreateEditOptions() *ServiceEditOptions {
	return &ServiceEditOptions{}
}

func (h *Handler) RegisterEditFlags(cmd *cobra.Command, opts *ServiceEditOptions) {
	registrar := &flagRegistrar{}
	registrar.RegisterEditFlags(cmd, opts)
}
