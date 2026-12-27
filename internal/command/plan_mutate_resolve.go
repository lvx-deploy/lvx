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
	"context"

	"github.com/spf13/cobra"

	"lvx-deploy/internal/clioutput"
	"lvx-deploy/internal/defaults"
	"lvx-deploy/internal/flags"
)

// BindResolveVerboseFlag registers -v for resolve summaries.
func BindResolveVerboseFlag(cmd *cobra.Command, opts interface{ ResolveVerboseFlag() *bool }) {
	cmd.Flags().BoolVarP(opts.ResolveVerboseFlag(), flags.Verbose, flags.VerboseShort, false, flags.ResolveVerboseDesc)
}

// BindResolveDebugFlag registers --debug for raw resolve clioutput.
func BindResolveDebugFlag(cmd *cobra.Command, opts interface{ ResolveDebugFlag() *bool }) {
	cmd.Flags().BoolVarP(opts.ResolveDebugFlag(), flags.Debug, flags.DebugShort, false, flags.ResolveDebugDesc)
}

func withPlanMutateResolveContext(ctx context.Context, opts interface {
	ResolveVerboseFlag() *bool
	ResolveDebugEnabled() bool
}) context.Context {
	if *opts.ResolveVerboseFlag() || defaults.EnvTruthy(defaults.ResolveVerboseEnv) {
		ctx = clioutput.WithResolveVerbose(ctx, true)
	}
	if opts.ResolveDebugEnabled() || defaults.EnvTruthy(defaults.ResolveDebugEnv) {
		ctx = clioutput.WithResolveDebug(ctx, true)
	}
	return ctx
}
