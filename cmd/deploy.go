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

package cmd

import (
	"fmt"
	"lvx-deploy/internal/cli"
	"lvx-deploy/internal/defaults"
	"lvx-deploy/internal/deploy"
	"lvx-deploy/internal/deploycommand"
	"lvx-deploy/internal/flags"

	"github.com/spf13/cobra"
)

var (
	deployVerbose           bool
	deployYes               bool
	deployDryRun            bool
	deployWaitServices      bool
	deployNoWaitServices    bool
	deployKeepLocal         bool
	deployAcceptStagingType string
)

var deployCmd = &cobra.Command{
	Use:   "deploy",
	Short: "Deploy planned changes to your AWS account",
	Long: fmt.Sprintf(`Apply changes from %s so deployed cloud resources match the plan.

Creates, updates, or deletes components (network, images, services, endpoints, keys, and related resources). Run "lvx plan" first to preview pending work.

Re-run while image builds, model staging, or service startup is in progress to reconcile and resume watching without applying unrelated plan changes. --yes does not bypass the in-flight guard when other work is still running.`,
		defaults.PlanFileName),
	RunE:         runDeploy,
	SilenceUsage: true,
}

func init() {
	deployCmd.Flags().BoolVarP(&deployVerbose, flags.Verbose, flags.VerboseShort, false, flags.VerboseDesc)
	deployCmd.Flags().BoolVarP(&deployYes, flags.Yes, flags.YesShort, false, flags.YesDesc)
	deployCmd.Flags().BoolVar(&deployWaitServices, "wait-services", false, "Wait for services to pass startup health checks")
	deployCmd.Flags().BoolVar(&deployNoWaitServices, "no-wait-services", false, "Do not wait for services to start after provisioning")
	deployCmd.Flags().BoolVar(&deployDryRun, flags.DryRun, false, flags.DryRunDesc)
	deployCmd.Flags().StringVar(&deployAcceptStagingType, "accept-staging-type", "", "Accept the proposed non-default model staging worker type (exact instance type)")
	deployCmd.Flags().BoolVarP(&deployKeepLocal, flags.KeepLocal, flags.KeepLocalShort, false, flags.KeepLocalDesc)
}

func runDeploy(cmd *cobra.Command, _ []string) error {
	waitPolicy := deploy.ServiceWaitAuto
	switch {
	case deployWaitServices && deployNoWaitServices:
		return fmt.Errorf("cannot use --wait-services and --no-wait-services together")
	case deployWaitServices:
		waitPolicy = deploy.ServiceWaitAlways
	case deployNoWaitServices:
		waitPolicy = deploy.ServiceWaitNever
	}

	return deploycommand.Run(cmd.Context(), deploycommand.RunOptions{
		Verbose:           deployVerbose,
		AcceptStagingType: deployAcceptStagingType,
		Yes:               deployYes,
		DryRun:            deployDryRun,
		KeepLocal:         deployKeepLocal,
		WaitServices:      waitPolicy,
		LiveFooter:        cli.StdoutIsTerminal(),
	})
}
