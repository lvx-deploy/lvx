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
	"context"
	"errors"
	"sync"

	"lvx-deploy/internal/clioutput"
	"lvx-deploy/internal/cloudbootstrap"
	"lvx-deploy/internal/credentials"
	"lvx-deploy/internal/defaults"
	"lvx-deploy/internal/deploy"
	"lvx-deploy/internal/deploycommand"
	"lvx-deploy/internal/flags"
	"lvx-deploy/internal/instance"
	"lvx-deploy/internal/plan"
	"lvx-deploy/internal/planner"
	"lvx-deploy/internal/repository"
	plantypes "lvx-deploy/internal/types/plan"
	"lvx-deploy/internal/types/state"

	"github.com/spf13/cobra"
)

var (
	planVerbose bool
)

var planCmd = &cobra.Command{
	Use:   "plan",
	Short: "Show pending changes",
	Long: `Compare lvx-plan.yaml to lvx-state.yaml to show what changes deploy will make.

When EC2 can be queried, planned images and services still on the unchecked g5.xlarge
default are updated to the closest eligible single-NVIDIA-GPU x86_64 type the project
region offers. Only g5.xlarge is release-qualified for v0.1.

Stale on_deploy intent is cleared from the plan when state already shows completed
staging or image build work (no cloud sync; run lvx staging to refresh state).`,
	RunE: runPlan,
}

func init() {
	planCmd.Flags().BoolVarP(&planVerbose, flags.Verbose, flags.VerboseShort, false, flags.VerboseDesc)
}

func runPlan(cmd *cobra.Command, args []string) (err error) {
	previous := cmd.Context()
	ctx, release, err := repository.BeginMutation(previous, repository.FromContext(previous))
	if err != nil {
		return err
	}
	cmd.SetContext(ctx)
	defer func() { cmd.SetContext(previous); err = errors.Join(err, release()) }()
	repo := repository.FromContext(ctx)
	statePrj, planPrj, err := repo.ReadBothProjects()
	if err != nil {
		return err
	}
	if err := repository.ValidateAWSPlan(planPrj); err != nil {
		return err
	}
	cp := clioutput.ConsoleFromContext(cmd.Context())

	// Validate the repository snapshot before plan cleanup, cloud reads, or
	// instance reconciliation can mutate local intent. This is the same policy
	// gate used by deploy and catches hand-edited unsupported plans locally.
	projectPlanEarly, err := repository.MergeProjects(planPrj, statePrj)
	if err != nil {
		return err
	}
	projectStateEarly := repository.RuntimeFromState(statePrj)
	execPlanEarly, err := planner.BuildExecutionPlan(&projectPlanEarly, &projectStateEarly, planner.ExecutionPlanOptions{
		Mode: planner.PlanModeLocal,
	})
	if err != nil {
		return err
	}
	if err := deploy.ValidateInferenceExecutionPlan(&projectPlanEarly, execPlanEarly); err != nil {
		header := clioutput.CommandHeaderFromProjects(cp.Styles(), "Plan", planPrj, statePrj)
		if writeErr := cp.Block(header); writeErr != nil {
			return writeErr
		}
		return deploycommand.PresentInferencePolicyBlockers(cp, err)
	}

	if deploy.ClearStagedOnDeploy(&planPrj, &statePrj) {
		if err := repo.WritePlan(planPrj); err != nil {
			return err
		}
	}

	page := clioutput.NewCompactPage(clioutput.AsSession(cp))
	header := clioutput.CommandHeaderFromProjects(cp.Styles(), "Plan", planPrj, statePrj)
	if err := page.Start(header); err != nil {
		return err
	}
	ctx = clioutput.ContextWithAvailabilityActivity(ctx, page.Note)
	reconciled, awsSession, sessionErr, err := preparePlanAWS(ctx, page, &planPrj, &statePrj)
	if err != nil {
		return err
	}
	if reconciled.Changed {
		if err := repo.WritePlan(planPrj); err != nil {
			return err
		}
	}

	projectPlan, err := repository.MergeProjects(planPrj, statePrj)
	if err != nil {
		return err
	}
	projectState := repository.RuntimeFromState(statePrj)

	execPlan, err := planner.BuildExecutionPlan(&projectPlan, &projectState, planner.ExecutionPlanOptions{
		Mode: planner.PlanModeLocal,
	})
	if err != nil {
		return err
	}

	shortfalls := checkPlanCapacity(ctx, execPlan, &projectPlan, awsSession, sessionErr, page.Note, &reconciled)
	formatter := plan.NewFormatterFromExecutionPlan(
		execPlan,
		defaults.PlanFileName,
		defaults.StateFileName,
		planVerbose,
	)
	formatter.WithAvailableTokens(credentials.TokensInEnvironment()).WithOmitHeader().WithEntryDiffs(true).WithStyles(cp.Styles()).
		WithReconcileNotes(reconciled.Infos, reconciled.Warnings).WithQuotaShortfalls(shortfalls)
	return page.Finish(formatter.Format())
}

// preparePlanAWS overlaps the regional instance-type read with opening the deploy-role
// session. Quota math still waits for both, because demand depends on the reconciled plan.
func preparePlanAWS(
	ctx context.Context,
	page *clioutput.CompactPage,
	planPrj *plantypes.Project,
	statePrj *state.Project,
) (instance.ReconcileReport, *cloudbootstrap.AWSSession, error, error) {
	_, bootErr := cloudbootstrap.EnsureBootstrapped(*statePrj)

	var wg sync.WaitGroup
	var report instance.ReconcileReport
	var reconcileErr error
	var session cloudbootstrap.AWSSession
	var sessionErr error

	if bootErr == nil {
		page.Note(clioutput.ResolvingAWSCredentialsLine())
		planSnap := *planPrj
		stateSnap := *statePrj
		wg.Add(1)
		go func() {
			defer wg.Done()
			session, sessionErr = cloudbootstrap.OpenAWSSessionFromProjects(ctx, planSnap, stateSnap)
		}()
	}
	wg.Add(1)
	go func() {
		defer wg.Done()
		report, reconcileErr = instance.ReconcileDefaults(ctx, planPrj, statePrj)
	}()
	wg.Wait()

	if bootErr != nil {
		return report, nil, bootErr, reconcileErr
	}
	if sessionErr != nil {
		return report, nil, sessionErr, reconcileErr
	}
	return report, &session, nil, reconcileErr
}
