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

package key

import (
	"lvx-deploy/internal/command"
	"lvx-deploy/internal/flags"
	"lvx-deploy/internal/types"
	"lvx-deploy/internal/types/common"

	"github.com/spf13/cobra"
)

type Handler struct{}

var (
	_ command.RotatorProvider[types.Key] = (*Handler)(nil)
)

func (h *Handler) ComponentKind() common.ComponentKind {
	return common.ComponentKindKey
}

func (h *Handler) CommandShort() string {
	return "Manage API keys for endpoint authentication"
}

func (h *Handler) CommandLong() string {
	return `Keys are stored in AWS Secrets Manager and referenced from per-service auth manifests in project storage. lvx-auth sidecar enforces Bearer tokens and rate limits on instances.

Each key is bound to one endpoint at create time (lvx key add <endpoint>); endpoint cannot be changed on edit - add a new key or use endpoint service cutover to move traffic without changing URLs.

Use ` + "`lvx key rotate`" + ` to replace a secret; deploy syncs manifests and reloads the sidecar.`
}

func (h *Handler) FlagValidator() command.FlagValidator[*KeyAddOptions, *KeyEditOptions] {
	return &flagValidator{}
}

func (h *Handler) Adder() command.TypedAdder[types.Key, *KeyAddOptions] {
	a := &adder{}
	return command.TypedAdder[types.Key, *KeyAddOptions]{Create: a.AddNew, Validate: a.ValidateCanAdd}
}

func (h *Handler) Updater() command.TypedUpdater[types.Key, *KeyEditOptions] {
	u := &updater{}
	return command.TypedUpdater[types.Key, *KeyEditOptions]{Update: u.UpdateComponent, Validate: u.ValidateCanUpdate}
}

func (h *Handler) Deleter() command.TypedDeleter[types.Key] {
	d := &deleter{}
	return command.TypedDeleter[types.Key]{Check: d.CanDelete}
}

func (h *Handler) Rotator() command.Rotator[types.Key] {
	return &rotator{}
}

// ConfigurePositionalArgs configures the add command to accept an endpoint ID or name.
func (h *Handler) ConfigurePositionalArgs(cmd *cobra.Command) {
	cmd.Use = cmd.Use + " <endpoint>"
	cmd.Args = cobra.ExactArgs(1)
}

// CapturePositionalArgs captures the endpoint ref from the first positional argument.
func (h *Handler) CapturePositionalArgs(args []string, opts *KeyAddOptions) {
	if len(args) > 0 {
		opts.Endpoint = args[0]
	}
}

// ConfigureRefPositionalArgs configures edit/delete/describe commands to accept ID/name as positional arg.
func (h *Handler) ConfigureRefPositionalArgs(cmd *cobra.Command) {
	cmd.Use = cmd.Use + " <ref>"
	cmd.Args = cobra.ExactArgs(1)
}

// BindEditFlags handles post-parse binding for edit flags.
// It binds Name and Desc only if the user explicitly provided them.
func (h *Handler) BindEditFlags(cmd *cobra.Command, opts *KeyEditOptions) error {
	editOpts := opts

	if cmd.Flags().Changed(flags.Name) {
		val, _ := cmd.Flags().GetString(flags.Name)
		editOpts.Name = &val
	}

	if cmd.Flags().Changed(flags.Desc) {
		val, _ := cmd.Flags().GetString(flags.Desc)
		editOpts.Desc = &val
	}

	if cmd.Flags().Changed(flags.KeyRateLimitPerMin) {
		val, _ := cmd.Flags().GetInt(flags.KeyRateLimitPerMin)
		editOpts.RateLimitPerMin = &val
	}

	return nil
}

// BindAddFlags is required by the FlagBinder interface.
func (h *Handler) BindAddFlags(cmd *cobra.Command, opts *KeyAddOptions) error {
	return nil
}

func (h *Handler) CreateAddOptions() *KeyAddOptions {
	return &KeyAddOptions{}
}

func (h *Handler) RegisterAddFlags(cmd *cobra.Command, opts *KeyAddOptions) {
	registrar := &flagRegistrar{}
	registrar.RegisterAddFlags(cmd, opts)
}

func (h *Handler) CreateEditOptions() *KeyEditOptions {
	return &KeyEditOptions{}
}

func (h *Handler) RegisterEditFlags(cmd *cobra.Command, opts *KeyEditOptions) {
	registrar := &flagRegistrar{}
	registrar.RegisterEditFlags(cmd, opts)
}
