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
	"context"
	"os"
	"strings"

	"lvx-deploy/internal/awsregion"
	"lvx-deploy/internal/clioutput"
	"lvx-deploy/internal/cloudbootstrap"
	"lvx-deploy/internal/command"
	"lvx-deploy/internal/defaults"
	"lvx-deploy/internal/flags"
	"lvx-deploy/internal/project"
	"lvx-deploy/internal/validation"
	"lvx-deploy/internal/version"

	"github.com/spf13/cobra"
)

type initOpts struct {
	name string
	desc string

	awsProfile    string
	operatorRoles []string
	region        string
	cidr          string
	zoneCount     int
}

func InitCmd() *cobra.Command {
	opts := &initOpts{}

	cmd := &cobra.Command{
		Use:   "init",
		Short: "Initialize a project in the current folder",
		Long: `Write lvx-plan.yaml with default network and provider settings. No cloud API calls are made.

Run ` + "`lvx project bootstrap` next to bind the provider account and record state in lvx-state.yaml.",
		PreRunE: func(cmd *cobra.Command, _ []string) error { return initProjectPreRun(cmd, opts) },
		RunE: func(cmd *cobra.Command, _ []string) error {
			if err := initProject(cmd.Context(), opts); err != nil {
				return err
			}
			return nil
		},
	}

	cmd.Flags().StringVarP(&opts.name, flags.Name, flags.NameShort, "", flags.NameDesc)
	cmd.Flags().StringVarP(&opts.desc, flags.Desc, flags.DescShort, "", flags.DescDesc)
	cmd.Flags().StringVar(&opts.region, flags.Region, "", flags.RegionDesc)
	cmd.Flags().StringVar(&opts.awsProfile, flags.AWSProfile, "", flags.AWSProfileDesc)
	cmd.Flags().StringArrayVar(&opts.operatorRoles, flags.AWSOperatorRole, nil, flags.AWSOperatorRoleDesc+" (repeatable)")
	cmd.Flags().StringVar(&opts.cidr, flags.NetworkCIDR, "", flags.NetworkCIDRDesc)
	cmd.Flags().IntVar(&opts.zoneCount, flags.NetworkZoneCount, 0, flags.NetworkZoneCountDesc)

	requiredFlags := []string{flags.Name, flags.Region}
	for _, flag := range requiredFlags {
		if err := cmd.MarkFlagRequired(flag); err != nil {
			panic(err)
		}
	}

	return cmd
}

func init() {
	Cmd.AddCommand(InitCmd())
}

// ensureGitignore appends entry to the .gitignore file in dir, creating the
// file if it does not exist. If entry is already present as a whole line the
// file is not modified. Failures are silently ignored - a missing .gitignore
// entry is an inconvenience, not a correctness problem.
func ensureGitignore(dir, entry string) {
	path := dir + "/.gitignore"
	existing, err := os.ReadFile(path)
	if err == nil {
		for _, line := range strings.Split(string(existing), "\n") {
			if strings.TrimSpace(line) == entry {
				return // already present
			}
		}
		// Append, ensuring the file ends with a newline before our addition.
		content := string(existing)
		if len(content) > 0 && content[len(content)-1] != '\n' {
			content += "\n"
		}
		content += entry + "\n"
		_ = os.WriteFile(path, []byte(content), 0644)
		return
	}
	// File does not exist - create it.
	_ = os.WriteFile(path, []byte(entry+"\n"), 0644)
}

func initProjectPreRun(cmd *cobra.Command, opts *initOpts) error {
	errMsgs := []string{}

	if opts.name != "" {
		prepared, err := command.ApplyPreparedName(cmd.Context(), "project", opts.name, validation.PrepareProjectName)
		if err != nil {
			errMsgs = append(errMsgs, err.Error())
		} else {
			opts.name = prepared
		}
	}

	if err := validation.Desc(opts.desc); err != nil {
		errMsgs = append(errMsgs, err.Error())
	}

	if err := awsregion.Validate(opts.region); err != nil {
		errMsgs = append(errMsgs, err.Error())
	}

	if opts.cidr != "" {
		if err := validation.VPCCIDR(opts.cidr); err != nil {
			errMsgs = append(errMsgs, err.Error())
		}
	}

	if opts.zoneCount != 0 {
		if err := validation.NetworkZoneCount(opts.zoneCount); err != nil {
			errMsgs = append(errMsgs, err.Error())
		}
	}

	for _, role := range opts.operatorRoles {
		if err := cloudbootstrap.ValidateBootstrapPrincipalARN(role); err != nil {
			errMsgs = append(errMsgs, err.Error())
		}
	}

	return clioutput.DisplayValidationErrors(cmd.Context(), errMsgs)
}

func initProject(ctx context.Context, opts *initOpts) error {
	presenter := clioutput.ConsoleFromContext(ctx)

	sty := presenter.Styles()
	versionBlock := clioutput.FormatBrandASCIIArt(sty, version.Banner()) + version.GetInfo().String()
	_ = presenter.Block(versionBlock)

	planProject, exists, err := command.ReadPlanIfExists(ctx)
	if err != nil {
		return err
	}
	if exists {
		msg := clioutput.DefaultMessageRegistry.Get(clioutput.InfoProjectExists, planProject.Name, planProject.ID)
		_ = presenter.Message(msg)

		return nil
	}

	creator := project.Creator{}
	newProject := creator.CreateNew(opts.name, opts.desc, opts.region, opts.awsProfile, opts.operatorRoles, opts.cidr, opts.zoneCount)

	if err := command.SavePlan(ctx, newProject); err != nil {
		return err
	}

	// Gitignore machine-local LVX Deploy config (profile overrides, etc.).
	ensureGitignore(".", defaults.LocalConfigDir+"/")

	msg := clioutput.DefaultMessageRegistry.Get(clioutput.SuccessProjectCreated, defaults.PlanFileName)
	clioutput.PresentSuccessPlanEntryChange(presenter, msg, nil, newProject)
	commitHint := clioutput.DefaultMessageRegistry.Get(clioutput.InfoProjectInitCommitHint)
	_ = presenter.Message(commitHint)
	return nil
}
