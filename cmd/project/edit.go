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
	"fmt"
	"time"

	"lvx-deploy/internal/awsregion"
	"lvx-deploy/internal/clioutput"
	"lvx-deploy/internal/cloudbootstrap"
	"lvx-deploy/internal/command"
	"lvx-deploy/internal/flags"
	"lvx-deploy/internal/planpreview"
	projectpkg "lvx-deploy/internal/project"
	"lvx-deploy/internal/types/plan"
	"lvx-deploy/internal/validation"

	"github.com/spf13/cobra"
)

type editOpts struct {
	name *string
	desc *string

	awsProfile    *string
	operatorRoles *[]string
	region        *string
}

func EditCmd() *cobra.Command {
	opts := &editOpts{}

	cmd := &cobra.Command{
		Use:     "edit",
		Short:   "Edit project settings",
		PreRunE: func(cmd *cobra.Command, _ []string) error { return editProjectPreRun(cmd, opts) },
		RunE: func(cmd *cobra.Command, _ []string) error {
			if err := editProject(cmd.Context(), opts); err != nil {
				return err
			}
			return nil
		},
		SilenceUsage: true,
	}

	var tempName, tempDesc, tempAWSProfile, tempRegion string
	var tempOperatorRoles []string
	cmd.Flags().StringVarP(&tempName, flags.Name, flags.NameShort, "", flags.NameDesc)
	cmd.Flags().StringVarP(&tempDesc, flags.Desc, flags.DescShort, "", flags.DescDesc)
	cmd.Flags().StringVar(&tempAWSProfile, flags.AWSProfile, "", flags.AWSProfileDesc)
	cmd.Flags().StringArrayVar(&tempOperatorRoles, flags.AWSOperatorRole, nil, flags.AWSOperatorRoleDesc+" (repeatable)")
	cmd.Flags().StringVar(&tempRegion, flags.Region, "", flags.RegionDesc)

	cmd.PreRunE = func(cmd *cobra.Command, args []string) error {
		if cmd.Flags().Changed(flags.Name) {
			opts.name = &tempName
		}
		if cmd.Flags().Changed(flags.Desc) {
			opts.desc = &tempDesc
		}
		if cmd.Flags().Changed(flags.AWSProfile) {
			opts.awsProfile = &tempAWSProfile
		}
		if cmd.Flags().Changed(flags.AWSOperatorRole) {
			opts.operatorRoles = &tempOperatorRoles
		}
		if cmd.Flags().Changed(flags.Region) {
			opts.region = &tempRegion
		}
		return editProjectPreRun(cmd, opts)
	}

	return cmd
}

func init() {
	Cmd.AddCommand(EditCmd())
}

func editProjectPreRun(cmd *cobra.Command, opts *editOpts) error {
	errMsgs := []string{}

	if opts.name == nil && opts.desc == nil && opts.awsProfile == nil && opts.operatorRoles == nil && opts.region == nil {
		errMsgs = append(errMsgs, fmt.Sprintf(
			"must provide at least one field to update (--%s, --%s, --%s, --%s, or --%s)",
			flags.Name,
			flags.Desc,
			flags.Region,
			flags.AWSProfile,
			flags.AWSOperatorRole,
		))
	}

	if opts.name != nil {
		if *opts.name == "" {
			errMsgs = append(errMsgs, fmt.Sprintf("project --%s cannot be empty", flags.Name))
		} else if err := command.ApplyPreparedNamePtr(cmd.Context(), "project", opts.name, validation.PrepareProjectName); err != nil {
			errMsgs = append(errMsgs, err.Error())
		}
	}

	if opts.desc != nil && *opts.desc != "" {
		if err := validation.Desc(*opts.desc); err != nil {
			errMsgs = append(errMsgs, err.Error())
		}
	}

	if opts.region != nil {
		if *opts.region == "" {
			errMsgs = append(errMsgs, fmt.Sprintf("--%s is a required project field and cannot be empty", flags.Region))
		} else if err := awsregion.Validate(*opts.region); err != nil {
			errMsgs = append(errMsgs, err.Error())
		}
	}

	if opts.operatorRoles != nil {
		for _, role := range *opts.operatorRoles {
			if err := cloudbootstrap.ValidateBootstrapPrincipalARN(role); err != nil {
				errMsgs = append(errMsgs, err.Error())
			}
		}
	}

	return clioutput.DisplayValidationErrors(cmd.Context(), errMsgs)
}

func editProject(ctx context.Context, opts *editOpts) error {
	_, planProj, err := command.ReadProjects(ctx)
	if err != nil {
		return err
	}
	if err := projectpkg.GuardPlanMutation(planProj); err != nil {
		return err
	}

	beforeSettings := planpreview.ProjectSettingsFrom(planProj)

	if opts.name != nil {
		planProj.Name = *opts.name
	}

	if opts.desc != nil {
		planProj.Desc = *opts.desc
	}

	if opts.awsProfile != nil {
		if planProj.Provider.AWS == nil {
			planProj.Provider.AWS = &plan.ProviderAWS{}
		}
		planProj.Provider.AWS.Profile = *opts.awsProfile
	}

	if opts.operatorRoles != nil {
		if planProj.Provider.AWS == nil {
			planProj.Provider.AWS = &plan.ProviderAWS{}
		}
		roles := cloudbootstrap.NormalizeOperatorRoleARNs(*opts.operatorRoles)
		planProj.Provider.AWS.OperatorRoles = roles
	}

	if opts.region != nil {
		if planProj.Provider.AWS == nil {
			planProj.Provider.AWS = &plan.ProviderAWS{}
		}
		planProj.Provider.AWS.Region = *opts.region
	}

	now := time.Now().UTC()
	planProj.Meta.UpdatedAt = &now

	if err := command.SavePlan(ctx, planProj); err != nil {
		return err
	}

	presenter := clioutput.FromContext(ctx)
	msg := clioutput.DefaultMessageRegistry.Get(clioutput.SuccessProjectEdited, planProj.Name, planProj.ID)
	clioutput.PresentPlanMutationOutcome(presenter, clioutput.PlanMutationOutcome{
		Success:   msg,
		Before:    beforeSettings,
		After:     planpreview.ProjectSettingsFrom(planProj),
		NextSteps: true,
	})
	return nil
}
