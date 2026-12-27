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

package staging

import (
	"lvx-deploy/internal/flags"

	"github.com/spf13/cobra"
)

var stagingVerbose bool

// Cmd is the root `lvx staging` command. It reconciles staging queues against
// cloud storage and displays current model staging and image build status for the
// AWS project configured in lvx-plan.yaml.
var Cmd = &cobra.Command{
	Use:   "staging",
	Short: "Show and reconcile staging status",
	Long: `Reconcile staging queues against S3, update local state, and
display the current status for model staging and image build assets.

When staging or build work is already satisfied in lvx-state.yaml, stale
on_deploy intent is cleared from lvx-plan.yaml.

Use -v to include bounded worker diagnostics captured for failed image builds.
Use "lvx staging cancel" to stop in-progress jobs immediately.

The AWS region is read from lvx-plan.yaml.`,
	RunE: func(cmd *cobra.Command, _ []string) error {
		return runStaging(cmd.Context())
	},
	SilenceUsage: true,
}

func init() {
	Cmd.Flags().BoolVarP(&stagingVerbose, flags.Verbose, flags.VerboseShort, false, flags.VerboseDesc)
}
