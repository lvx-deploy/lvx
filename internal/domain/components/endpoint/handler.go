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

package endpoint

import (
	"fmt"

	"lvx-deploy/internal/command"
	"lvx-deploy/internal/defaults"
	"lvx-deploy/internal/flags"
	"lvx-deploy/internal/types"
	"lvx-deploy/internal/types/common"

	"github.com/spf13/cobra"
)

type Handler struct{}

var (
	_ command.AddPostMessageProvider[types.Endpoint, *EndpointAddOptions]   = (*Handler)(nil)
	_ command.EditPostMessageProvider[types.Endpoint, *EndpointEditOptions] = (*Handler)(nil)
	_ command.AddCompanionProvider[types.Endpoint, *EndpointAddOptions]     = (*Handler)(nil)
	_ command.AddCompanionValidator                                         = (*Handler)(nil)
)

func (h *Handler) ComponentKind() common.ComponentKind {
	return common.ComponentKindEndpoint
}

func (h *Handler) CommandShort() string {
	return "Expose services via the load balancer (HTTP/HTTPS)"
}

func (h *Handler) CommandLong() string {
	return `Endpoints attach services to the network edge load balancer. An empty hostname yields HTTP; custom hostnames use HTTPS with provider-managed TLS (DNS steps during deploy).

Traffic flows load balancer → lvx-auth (:8080) → inference (:8000). Auth is required by default; --require-auth false allows anonymous access. Public endpoints still enforce a per-IP rate limit at the sidecar; use --public-rate-limit to override the default.
See ` + defaults.DocsURL + "/03-guides/abuse-protection/"
}

func (h *Handler) FlagValidator() command.FlagValidator[*EndpointAddOptions, *EndpointEditOptions] {
	return &flagValidator{}
}

func (h *Handler) Adder() command.TypedAdder[types.Endpoint, *EndpointAddOptions] {
	a := &adder{}
	return command.TypedAdder[types.Endpoint, *EndpointAddOptions]{Create: a.AddNew, Validate: a.ValidateCanAdd}
}

func (h *Handler) Updater() command.TypedUpdater[types.Endpoint, *EndpointEditOptions] {
	u := &updater{}
	return command.TypedUpdater[types.Endpoint, *EndpointEditOptions]{Update: u.UpdateComponent, Validate: u.ValidateCanUpdate}
}

func (h *Handler) Deleter() command.TypedDeleter[types.Endpoint] {
	d := &deleter{}
	return command.TypedDeleter[types.Endpoint]{Check: d.CanDelete}
}

// ConfigurePositionalArgs configures the add command to accept a service ID or name.
func (h *Handler) ConfigurePositionalArgs(cmd *cobra.Command) {
	cmd.Use = cmd.Use + " <service>"
	cmd.Args = endpointAddArgs
}

func endpointAddArgs(cmd *cobra.Command, args []string) error {
	switch len(args) {
	case 1:
		return nil
	case 2:
		if withKeyAllowsExtraPositional(cmd) {
			return nil
		}
		return fmt.Errorf("accepts 1 arg(s), received 2")
	default:
		return fmt.Errorf("accepts at most 2 arg(s), received %d", len(args))
	}
}

func withKeyAllowsExtraPositional(cmd *cobra.Command) bool {
	f := cmd.Flags().Lookup(flags.EndpointWithKey)
	if f == nil || !f.Changed {
		return false
	}
	v, ok := f.Value.(*withKeyFlagValue)
	if !ok {
		return false
	}
	return v.option.Enabled() && !v.option.ExplicitlyNamed()
}

// CapturePositionalArgs captures the service ref from the first positional argument.
func (h *Handler) CapturePositionalArgs(args []string, opts *EndpointAddOptions) {
	addOpts := opts
	if len(args) == 0 {
		return
	}
	addOpts.Service = args[0]
	if len(args) == 2 {
		addOpts.WithKey.SetPositionalKeyName(args[1])
	}
}

// ConfigureRefPositionalArgs configures edit/delete/describe commands to accept ID/name as positional arg.
func (h *Handler) ConfigureRefPositionalArgs(cmd *cobra.Command) {
	cmd.Use = cmd.Use + " <ref>"
	cmd.Args = cobra.ExactArgs(1)
}

func (h *Handler) CreateAddOptions() *EndpointAddOptions {
	return &EndpointAddOptions{}
}

func (h *Handler) RegisterAddFlags(cmd *cobra.Command, opts *EndpointAddOptions) {
	registrar := &flagRegistrar{}
	registrar.RegisterAddFlags(cmd, opts)
}

func (h *Handler) CreateEditOptions() *EndpointEditOptions {
	return &EndpointEditOptions{}
}

func (h *Handler) RegisterEditFlags(cmd *cobra.Command, opts *EndpointEditOptions) {
	registrar := &flagRegistrar{}
	registrar.RegisterEditFlags(cmd, opts)
}

// BindAddFlags handles post-parse binding for add flags.
func (h *Handler) BindAddFlags(cmd *cobra.Command, opts *EndpointAddOptions) error {
	addOpts := opts
	if cmd.Flags().Changed(flags.KeyRateLimitPerMin) && !addOpts.WithKey.Enabled() {
		return fmt.Errorf("--%s requires --%s", flags.KeyRateLimitPerMin, flags.EndpointWithKey)
	}
	if cmd.Flags().Changed(flags.EndpointPublicRateLimit) {
		if addOpts.RequireAuth {
			return fmt.Errorf("--%s requires --%s=false", flags.EndpointPublicRateLimit, flags.EndpointRequireAuth)
		}
		val, _ := cmd.Flags().GetInt(flags.EndpointPublicRateLimit)
		addOpts.PublicRateLimitPerMin = &val
	}
	return nil
}

// BindEditFlags handles post-parse binding for edit flags.
func (h *Handler) BindEditFlags(cmd *cobra.Command, opts *EndpointEditOptions) error {
	editOpts := opts

	if cmd.Flags().Changed(flags.Name) {
		val, _ := cmd.Flags().GetString(flags.Name)
		editOpts.Name = &val
	}

	if cmd.Flags().Changed(flags.Desc) {
		val, _ := cmd.Flags().GetString(flags.Desc)
		editOpts.Desc = &val
	}

	if cmd.Flags().Changed(flags.EndpointPathPrefix) {
		val, _ := cmd.Flags().GetString(flags.EndpointPathPrefix)
		editOpts.PathPrefix = &val
	}

	if cmd.Flags().Changed(flags.EndpointHostname) {
		val, _ := cmd.Flags().GetString(flags.EndpointHostname)
		editOpts.Hostname = &val
	}

	if cmd.Flags().Changed(flags.EndpointRequireAuth) {
		val, _ := cmd.Flags().GetBool(flags.EndpointRequireAuth)
		editOpts.RequireAuth = &val
	}

	if cmd.Flags().Changed(flags.EndpointPublicRateLimit) {
		val, _ := cmd.Flags().GetInt(flags.EndpointPublicRateLimit)
		editOpts.PublicRateLimitPerMin = &val
	}

	if cmd.Flags().Changed(flags.EndpointService) {
		val, _ := cmd.Flags().GetString(flags.EndpointService)
		editOpts.Service = val
		editOpts.ServiceSet = true
	}

	return nil
}
