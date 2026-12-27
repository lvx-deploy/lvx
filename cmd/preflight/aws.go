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
	"context"
	"fmt"
	"os"
	"strings"

	"lvx-deploy/internal/clioutput"
	"lvx-deploy/internal/cloudbootstrap"
	"lvx-deploy/internal/ec2quota"
	"lvx-deploy/internal/repository"
	"lvx-deploy/internal/staginginstance"
	"lvx-deploy/internal/types/common"
	"lvx-deploy/internal/types/state"

	"github.com/spf13/cobra"
)

func runPreflight(cmd *cobra.Command, opts *preflightOptions) error {
	ctx, cancel := context.WithTimeout(cmd.Context(), opts.timeout)
	defer cancel()

	presenter := clioutput.ConsoleFromContext(cmd.Context())
	sty := presenter.Styles()
	cliSession := clioutput.AsSession(presenter)

	repo := repository.New()
	statePrj, planPrj, err := repo.ReadBothProjects()
	if err != nil {
		return err
	}
	if err := repository.ValidateAWSPlan(planPrj); err != nil {
		return err
	}

	projectName := planPrj.Name
	projectID := planPrj.ID

	page := clioutput.NewCompactPage(cliSession)
	if err := page.Start(clioutput.CommandHeaderFromProjects(sty, "Preflight", planPrj, statePrj)); err != nil {
		return err
	}

	page.Note(clioutput.ResolvingAWSCredentialsLine())
	awsSession, err := cloudbootstrap.OpenAWSSession(ctx, repo)
	if err != nil {
		failCtx := cloudbootstrap.SessionFailureContextFromPlan(planPrj, "Preflight")
		failCtx.PreflightStyle = true
		failCtx.Account = accountIDFromState(statePrj)
		failCtx.HeaderAlreadyShown = true
		if cloudbootstrap.WriteSessionFailure(presenter, sty, failCtx, err) {
			return clioutput.Displayed(err)
		}
		return err
	}

	statePrj = awsSession.State
	planPrj = awsSession.Plan
	pc, err := buildPreflightContext(
		planPrj,
		statePrj,
		awsSession.Binding,
		awsSession.OperatorPrincipalARN,
		repository.AWSOperatorRolesFromPlan(planPrj),
	)
	if err != nil {
		return fmt.Errorf("failed to build deploy execution plan for preflight: %w", err)
	}

	var stagingSelectionErr error
	if pc.QuotaDemand.ModelStaging.NeedsWorkerCreate {
		selection, selectErr := staginginstance.Discover(ctx, awsSession.Config, pc.StagingProject)
		if selectErr != nil {
			stagingSelectionErr = selectErr
		} else {
			pc.QuotaDemand.ModelStaging.InstanceType = selection.Candidate.InstanceType
			pc.QuotaDemand.ModelStaging.VCPUs = int(selection.Candidate.VCPUs)
			page.Note(selection.Note())
		}
	}

	var quotaReport ec2quota.Report
	var quotaErr error
	if stagingSelectionErr != nil {
		quotaErr = stagingSelectionErr
	} else if pc.NeedsEC2CapacityCheck {
		clioutput.NoteQuotaFetches(page.Note, pc.Region)
		quotaReport, quotaErr = defaultQuotaEvaluator(ctx, awsSession.Config, pc.QuotaDemand)
	}

	page.Note(clioutput.RunningPreflightChecksLine())
	summary, runErr := awsPreflightRunner(
		ctx,
		awsSession.Config,
		awsSession.CredSource,
		awsSession.Profile,
		awsSession.Region,
		opts.strict,
		pc,
		awsSession.DeployIdentity,
		quotaReport,
		quotaErr,
	)

	if runErr != nil {
		failCtx := cloudbootstrap.SessionFailureContextFromPlan(planPrj, "Preflight")
		failCtx.PreflightStyle = true
		failCtx.Account = accountIDFromState(statePrj)
		failCtx.HeaderAlreadyShown = true
		if cloudbootstrap.WriteSessionFailure(presenter, sty, failCtx, runErr) {
			return clioutput.Displayed(runErr)
		}
		return runErr
	}

	successEntries := []clioutput.HeaderEntry{
		{Key: "Provider", Value: string(common.ProviderAWS)},
		{Key: "Region", Value: summary.Region},
		{Key: "Account", Value: summary.Account},
	}
	if err := page.Finish(formatPreflightSuccessText(sty, projectName, projectID, successEntries, summary, true)); err != nil {
		return err
	}

	if summary.FailedCount > 0 {
		os.Exit(1)
	}
	if opts.strict && summary.WarnCount > 0 {
		os.Exit(1)
	}
	return nil
}

func accountIDFromState(statePrj state.Project) string {
	if statePrj.Provider.AWS == nil {
		return ""
	}
	return strings.TrimSpace(statePrj.Provider.AWS.AccountID)
}

func stagingSubnetFromState(statePrj state.Project) string {
	if statePrj.Network.AWS == nil {
		return ""
	}
	for _, sn := range statePrj.Network.AWS.Foundation.Subnets {
		if sn.Public && strings.TrimSpace(sn.ID) != "" {
			return sn.ID
		}
	}
	return ""
}
