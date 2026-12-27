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

package preflight

import (
	"time"

	"lvx-deploy/internal/defaults"

	"github.com/spf13/cobra"
)

type preflightOptions struct {
	timeout time.Duration
	strict  bool
}

// Cmd is the root `lvx preflight` command.
var Cmd = &cobra.Command{
	Use:   "preflight",
	Short: "Verify AWS credentials and deploy permissions",
	Long: `Run preflight checks to verify that LVX Deploy can authenticate to AWS and has the permissions needed to deploy.

Profile and region come from lvx-plan.yaml (profile may be overridden by
.lvx-deploy/local.yaml or AWS_PROFILE). When bootstrapped, preflight also verifies operator
access. Your login must match a project operator role.
See ` + defaults.DocsURL + `/03-guides/aws-access-and-team-setup/#if-preflight-fails-operator-access

Examples:
  lvx preflight
  lvx preflight --strict`,
	RunE: func(cmd *cobra.Command, _ []string) error {
		return runPreflight(cmd, preflightOpts)
	},
	SilenceUsage:  true,
	SilenceErrors: true,
}

var preflightOpts = &preflightOptions{
	timeout: 45 * time.Second,
}

func init() {
	Cmd.Flags().DurationVar(&preflightOpts.timeout, "timeout", 45*time.Second, "Overall timeout for the check")
	Cmd.Flags().BoolVar(&preflightOpts.strict, "strict", false, "Treat WARN as failure (non-zero exit)")
}
