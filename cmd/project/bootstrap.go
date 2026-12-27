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

package project

import (
	"time"

	"lvx-deploy/internal/defaults"
	"lvx-deploy/internal/flags"

	"github.com/spf13/cobra"
)

type bootstrapOptions struct {
	timeout       time.Duration
	awsProfile    string
	operatorRoles []string
}

func BootstrapCmd() *cobra.Command {
	opts := &bootstrapOptions{
		timeout: 15 * time.Minute,
	}

	cmd := &cobra.Command{
		Use:   "bootstrap",
		Short: "Bootstrap the project to your AWS account",
		Long: `Bootstrap the project to your AWS account using credentials from the
standard AWS SDK credential chain.

The AWS region comes from lvx-plan.yaml. Cloud bootstrap verifies your
credentials via STS, provisions a CloudFormation IAM stack (deploy + runtime roles),
records the AWS account ID, operator role, and deploy role in lvx-state.yaml, and verifies deploy
role assumption. The plan-configured region remains authoritative.

When no --operator-role or provider.aws.operator_roles is set, bootstrap resolves your current
SSO/IAM session to a stable IAM role ARN so teammates sharing that role can assume the deploy role.

Repeat --operator-role to trust multiple SSO permission sets.
See ` + defaults.DocsURL + `/03-guides/aws-access-and-team-setup/#team-setup

Run ` + "`lvx project init`" + ` first to create the local project before cloud bootstrap.

Examples:
  lvx project bootstrap
  lvx project bootstrap --aws-profile lvx-dev`,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return runBootstrap(cmd, opts)
		},
		SilenceUsage:  true,
		SilenceErrors: true,
	}

	cmd.Flags().DurationVar(&opts.timeout, "timeout", 15*time.Minute, "Overall timeout for bootstrap")
	cmd.Flags().StringVar(&opts.awsProfile, flags.AWSProfile, "", flags.AWSProfileDesc+" (saved to lvx-plan.yaml when set)")
	cmd.Flags().StringArrayVar(&opts.operatorRoles, flags.AWSOperatorRole, nil, flags.AWSOperatorRoleDesc+" (repeatable)")

	return cmd
}

func init() {
	Cmd.AddCommand(BootstrapCmd())
}
