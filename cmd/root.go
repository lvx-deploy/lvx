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
	"os"

	awscmd "lvx-deploy/cmd/aws"
	"lvx-deploy/cmd/credentials"
	"lvx-deploy/cmd/network"
	"lvx-deploy/cmd/preflight"
	"lvx-deploy/cmd/project"
	"lvx-deploy/cmd/project/audit"
	"lvx-deploy/cmd/project/prune"
	"lvx-deploy/cmd/staging"
	"lvx-deploy/internal/cli"
	"lvx-deploy/internal/clioutput"
	"lvx-deploy/internal/command"
	"lvx-deploy/internal/domain/components/endpoint"
	"lvx-deploy/internal/domain/components/image"
	"lvx-deploy/internal/domain/components/key"
	"lvx-deploy/internal/domain/components/model"
	"lvx-deploy/internal/domain/components/service"
	"lvx-deploy/internal/types/common"
	"lvx-deploy/internal/version"

	"github.com/spf13/cobra"
)

var rootCmd = &cobra.Command{
	Use:           "lvx",
	Short:         "Deploy text-generation models to AWS as authenticated vLLM APIs",
	SilenceErrors: true,
	SilenceUsage:  true,
	Long: `LVX Deploy is an open-source CLI that provisions inference in your AWS account. The v0.1 supported path is a Hugging Face text-generation model served by vLLM on one NVIDIA GPU (x86_64), with authenticated /v1/models and /v1/chat/completions APIs. The AWS region and optional profile are configured in lvx-plan.yaml.

A project is a directory with lvx-plan.yaml (what you want) and lvx-state.yaml (what is deployed). Edit the plan with subcommands (image, service, endpoint, key, …), preview changes with plan, and apply them with deploy.

Typical first run (new directory):
  lvx project init --name my-project --region us-west-2
  lvx project bootstrap
  lvx image add …
  lvx deploy
  lvx network edge add
  lvx deploy
  lvx service add …
  lvx endpoint add … --with-key
  lvx plan
  lvx deploy

  lvx preflight          Verify cloud credentials and permissions
  lvx project --help     Project setup, audit, and cleanup
  lvx aws --help         Explicit AWS project purge`,
}

func Execute() {
	cmd, err := rootCmd.ExecuteC()
	if err != nil {
		clioutput.ReportError(cmd.Context(), err)
		os.Exit(1)
	}
}

func init() {
	defaultRootHelp := rootCmd.HelpFunc()
	rootCmd.SetHelpFunc(func(cmd *cobra.Command, args []string) {
		if cmd == rootCmd && cli.StdoutIsTerminal() {
			info := version.GetInfo()
			presenter := clioutput.NewConsolePresenter()
			_ = presenter.Block(clioutput.FormatBrandASCIIArt(presenter.Styles(), version.Banner()) + info.String())
			cmd.SetOut(presenter.Stdout())
		}
		defaultRootHelp(cmd, args)
	})

	rootCmd.PersistentPreRunE = func(cmd *cobra.Command, _ []string) error {
		cmd.SetContext(clioutput.WithPresenter(cmd.Context(), clioutput.NewConsolePresenter()))
		return nil
	}

	rootCmd.AddCommand(versionCmd)
	rootCmd.AddCommand(updateCmd)

	projectCmd := command.ProtectMutations(project.Cmd)
	// Audit and prune retain their existing local-session behavior.
	projectCmd.AddCommand(audit.NewCommand(), prune.NewCommand())
	rootCmd.AddCommand(projectCmd)
	rootCmd.AddCommand(awscmd.NewCommand())

	rootCmd.AddCommand(preflight.Cmd)
	rootCmd.AddCommand(staging.Cmd)

	rootCmd.AddCommand(command.ProtectMutations(network.Cmd))
	rootCmd.AddCommand(command.ProtectMutations(credentials.Cmd))

	modelHandler, imageHandler, serviceHandler := &model.Handler{}, &image.Handler{}, &service.Handler{}
	endpointHandler, keyHandler := &endpoint.Handler{}, &key.Handler{}
	deleters := map[common.ComponentKind]command.DeleteAdapter{
		common.ComponentKindModel:    modelHandler.PlanAdapter(),
		common.ComponentKindImage:    imageHandler.PlanAdapter(),
		common.ComponentKindService:  serviceHandler.PlanAdapter(),
		common.ComponentKindEndpoint: endpointHandler.PlanAdapter(),
		common.ComponentKindKey:      keyHandler.PlanAdapter(),
	}
	adapters := command.AdapterRegistry{Deleters: deleters, AddKey: keyHandler.PlanAdapter().Add}
	rootCmd.AddCommand(command.NewCommandSet(modelHandler, adapters).CreateCommands())
	imageCmd := command.NewCommandSet(imageHandler, adapters).CreateCommands()
	addImageRecoveryCommands(imageCmd)
	rootCmd.AddCommand(imageCmd)
	rootCmd.AddCommand(newInferenceConfigCommand())
	rootCmd.AddCommand(command.NewCommandSet(serviceHandler, adapters).CreateCommands())
	rootCmd.AddCommand(command.NewCommandSet(endpointHandler, adapters).CreateCommands())
	rootCmd.AddCommand(command.NewCommandSet(keyHandler, adapters).CreateCommands())

	rootCmd.AddCommand(planCmd)
	rootCmd.AddCommand(deployCmd)
}
