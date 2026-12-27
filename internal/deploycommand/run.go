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

package deploycommand

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"lvx-deploy/internal/cli"
	"lvx-deploy/internal/clioutput"
	"lvx-deploy/internal/cloudbootstrap"
	"lvx-deploy/internal/credentials"
	"lvx-deploy/internal/defaults"
	"lvx-deploy/internal/deploy"
	"lvx-deploy/internal/deploy/inflight"
	"lvx-deploy/internal/deploy/render"
	"lvx-deploy/internal/deployinit"
	"lvx-deploy/internal/deploypolicy"
	"lvx-deploy/internal/ec2quota"
	"lvx-deploy/internal/inferencefix"
	"lvx-deploy/internal/instance"
	"lvx-deploy/internal/plan"
	"lvx-deploy/internal/planner"
	"lvx-deploy/internal/repository"
	"lvx-deploy/internal/staginginstance"
	"lvx-deploy/internal/types/common"
	plantypes "lvx-deploy/internal/types/plan"
)

// RunOptions configures a deploy execution.
type RunOptions struct {
	Verbose           bool
	Yes               bool
	DryRun            bool
	KeepLocal         bool
	WaitServices      deploy.ServiceWaitPolicy
	Interactive       bool
	LiveFooter        bool
	SkipPlanOutput    bool
	AcceptStagingType string
}

// Run executes lvx deploy with the given options.
func Run(ctx context.Context, opts RunOptions) (err error) {
	ctx, release, err := repository.BeginMutation(ctx, repository.FromContext(ctx))
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, release()) }()
	ctx, stop := deploySignalContext(ctx)
	defer stop()

	repo := repository.FromContext(ctx)
	statePrj, planPrj, err := repository.ReadBothProjectsForAWS(repo)
	if err != nil {
		return err
	}

	orchestrator, err := deploy.NewOrchestrator(&planPrj, &statePrj, deploy.WithRepository(repo))
	if err != nil {
		return fmt.Errorf("failed to create deployment orchestrator: %w", err)
	}

	presenter := clioutput.ConsoleFromContext(ctx)

	execPlanEarly, inFlightEarly, sessionEarly, err := classifyDeploySessionLocal(orchestrator)
	if err != nil {
		return fmt.Errorf("failed to classify deploy session: %w", err)
	}
	if err := deploy.ValidateInferenceExecutionPlan(orchestrator.Project, execPlanEarly); err != nil {
		return PresentInferencePolicyBlockers(presenter, err)
	}
	if sessionEarly.Kind == inflight.SessionBlocked {
		if err := writeDeploySessionBlocked(presenter, inFlightEarly); err != nil {
			return err
		}
		return clioutput.Displayed(deploySessionBlockedError())
	}
	interactive := opts.Interactive
	if !opts.Interactive && !opts.DryRun {
		interactive = cli.StdinIsTerminal()
	}
	orchestrator.SetRenderer(
		render.NewRendererWithStyles(presenter.Stdout(), presenter.Styles()).
			WithVerbose(opts.Verbose).
			WithInteractive(interactive).
			WithLiveFooter(opts.LiveFooter).
			WithAWSRegion(strings.TrimSpace(planPrj.Provider.AWS.Region)),
	)

	awsSessionReady, err := registerDeployProviders(ctx, opts, orchestrator, planPrj, presenter)
	if err != nil {
		return err
	}

	var instanceReconcile instance.ReconcileReport
	var availabilityNotes []string
	if awsSessionReady {
		fetchCtx := clioutput.ContextWithAvailabilityActivity(ctx, func(line string) {
			availabilityNotes = append(availabilityNotes, line)
		})
		instanceReconcile, err = persistInstanceReconcile(fetchCtx, repo, orchestrator, &planPrj, &statePrj)
		if err != nil {
			return err
		}
	}

	if !opts.DryRun {
		orchestrator.RememberLegacyDeployment(execPlanEarly, inFlightEarly)
		defer inferencefix.Observe(ctx, repo, statePrj.Images, interactive && !opts.Yes)()
		if err := deploy.ReconcileInFlight(ctx, orchestrator); err != nil {
			return fmt.Errorf("failed to reconcile in-flight deploy work: %w", err)
		}
	}

	execPlan, dryRunPlanLocalOnly, err := buildDeployExecutionPlan(orchestrator, awsSessionReady, opts.DryRun)
	if err != nil {
		return fmt.Errorf("failed to build execution plan: %w", err)
	}
	if err := deploy.ValidateInferenceExecutionPlan(orchestrator.Project, execPlan); err != nil {
		return PresentInferencePolicyBlockers(presenter, err)
	}

	inFlight := inflight.DetectInFlight(orchestrator.Project)
	session := resolveDeploySession(execPlan, inFlight, orchestrator.Project)

	if session.Kind == inflight.SessionBlocked {
		if err := writeDeploySessionBlocked(presenter, inFlight); err != nil {
			return err
		}
		return clioutput.Displayed(deploySessionBlockedError())
	}

	if !opts.DryRun && session.ShouldDeploy && session.Kind != inflight.SessionResume &&
		!defaults.E2EStubAWSEnabled() && execPlan.Diff != nil {
		dockerHub := execPlan.Diff.Credentials.DockerHubSecret
		if execPlan.NeedsImageBuild() || dockerHub == common.ActionCreate || dockerHub == common.ActionUpdate {
			if !cloudbootstrap.BootstrapTemplateIsCurrent(cloudbootstrap.BootstrapBindingFromState(statePrj)) {
				return fmt.Errorf("ECR runtime cache setup requires the current bootstrap permissions; run `lvx project bootstrap` and retry deploy")
			}
		}
	}

	// Resolve the staging worker before quota checks and confirmation. Do not
	// change it at launch if offerings or capacity change after confirmation.
	if session.ShouldDeploy && session.Kind != inflight.SessionResume && execPlan.Diff != nil && execPlan.Diff.Models.NeedsWorkerCreate {
		cfg, _, ok := deployAWSConfig(orchestrator)
		if ok {
			selection, selectErr := staginginstance.Discover(ctx, cfg, orchestrator.Project)
			if selectErr != nil {
				return fmt.Errorf("model staging worker selection: %w", selectErr)
			}
			orchestrator.Project.ModelStagingWorkerType = selection.Candidate.InstanceType
			orchestrator.Project.ModelStagingWorkerVCPUs = int(selection.Candidate.VCPUs)
			instanceReconcile.Infos = append(instanceReconcile.Infos, selection.Note())
		} else if opts.DryRun {
			instanceReconcile.Warnings = append(instanceReconcile.Warnings, "Model staging worker availability was not checked")
		} else {
			return fmt.Errorf("cannot resolve model staging worker without AWS configuration")
		}
	}

	showPlanOutput := !opts.SkipPlanOutput && session.ShowPlan

	if session.Kind == inflight.SessionResume && !showPlanOutput {
		if err := writeDeployResumeHeader(presenter, orchestrator.Project, orchestrator.RuntimeObservedProject(), inFlight); err != nil {
			return err
		}
	}

	if !opts.DryRun {
		if execPlan.AWSEnriched {
			if err := orchestrator.WriteObservedState(); err != nil {
				return fmt.Errorf("failed to persist network readiness audit: %w", err)
			}
		}
	}

	deployFormatter := plan.NewFormatterFromExecutionPlan(
		execPlan,
		defaults.PlanFileName,
		defaults.StateFileName,
		opts.Verbose,
	).WithAvailableTokens(credentials.TokensInEnvironment()).WithHideDeployHint().WithProductOnlyHeader().WithEntryDiffs(true).WithStyles(presenter.Styles()).
		WithReconcileNotes(instanceReconcile.Infos, instanceReconcile.Warnings)

	var quotaShortfalls []ec2quota.FamilyResult
	quotaPreview := awsSessionReady && shouldCheckQuotaForDeploy(session, execPlan, statePrj)
	if quotaPreview && !showPlanOutput {
		quotaShortfalls = quotaShortfallsForDeploy(ctx, orchestrator, statePrj, execPlan, nil)
		deployFormatter.WithQuotaShortfalls(quotaShortfalls)
	}

	if showPlanOutput {
		// Plan preview uses the same plan.Formatter path as lvx plan (Plan Diff Summary + Order of Operations).
		if err := writeDeployPlanPreview(presenter, deployFormatter, quotaPreview, availabilityNotes, func(note func(string)) []ec2quota.FamilyResult {
			quotaShortfalls = quotaShortfallsForDeploy(ctx, orchestrator, statePrj, execPlan, note)
			return quotaShortfalls
		}); err != nil {
			return err
		}
		if shouldWarnNetworkEdgeDelete(execPlan.Diff) {
			_ = presenter.Message(clioutput.DefaultMessageRegistry.Get(clioutput.WarnNetworkEdgeDelete))
		}
		if shouldWarnNetworkEdgeDNS(execPlan.Diff) {
			_ = presenter.Message(clioutput.DefaultMessageRegistry.Get(clioutput.WarnNetworkEdgeDNS))
		}

		if opts.DryRun && dryRunPlanLocalOnly {
			_ = presenter.Message(clioutput.DefaultMessageRegistry.Get(clioutput.InfoDryRunPlanLocalOnly))
		}
	}

	if session.ShouldDeploy {
		assessment := deploypolicy.Assess(execPlan.Diff, quotaShortfalls)
		if len(assessment.Blockers) > 0 {
			return fmt.Errorf("Deployment blocked: %w", plan.DeployBlockerError(assessment))
		}
	}

	if !session.ShouldDeploy {
		if !opts.DryRun {
			return orchestrator.ClearDeploymentTimer()
		}
		return nil
	}

	if !opts.DryRun && session.Kind != inflight.SessionResume && execPlan.Diff != nil && execPlan.Diff.Models.NeedsWorkerCreate {
		if err := validateStagingAcceptance(orchestrator.Project.ModelStagingWorkerType, opts.AcceptStagingType); err != nil {
			return err
		}
	}

	skipConfirm := session.Kind == inflight.SessionResume || opts.Yes
	if !opts.DryRun && !skipConfirm {
		confirmPrompt := "Are you sure you want to proceed with deploying these changes?"
		if !presenter.Confirm(confirmPrompt) {
			_ = clioutput.PresentOperationCancelled(presenter)
			return nil
		}
	}

	orchestrator.ExecutionPlan = execPlan
	orchestrator.DocumentHeaderContinued = showPlanOutput || session.Kind == inflight.SessionResume
	orchestrator.ResumeMode = session.Kind == inflight.SessionResume

	if opts.DryRun {
		if err := orchestrator.SimulateDeployPlan(ctx); err != nil {
			return fmt.Errorf("dry run failed: %w", err)
		}
		_ = presenter.Message(clioutput.DefaultMessageRegistry.Get(clioutput.InfoDryRun))
		return nil
	}

	deploy.StdinIsTerminal = cli.StdinIsTerminal
	orchestrator.ServiceWaitPolicy = opts.WaitServices
	orchestrator.KeepLocal = opts.KeepLocal

	if err := orchestrator.DeployPlan(deploy.WithVerbose(ctx, opts.Verbose)); err != nil {
		return deploymentRunError(err)
	}

	if session.Kind == inflight.SessionResume {
		after := inflight.DetectInFlight(orchestrator.Project)
		if after.Any() && !orchestrator.DeployWatchDetached() {
			if err := writeDeployResumeStillInProgress(presenter); err != nil {
				return err
			}
		}
	}

	return nil
}

func deploymentRunError(err error) error {
	wrapped := fmt.Errorf("deployment failed: %w", err)
	var imageBuildErr *deploy.ImageBuildFailureError
	if errors.As(err, &imageBuildErr) {
		// The deploy renderer already emitted the concise per-image failure and
		// CloudWatch link. Preserve a non-zero exit without printing it again.
		return clioutput.Displayed(wrapped)
	}
	return wrapped
}

func registerDeployProviders(
	ctx context.Context,
	opts RunOptions,
	orchestrator *deploy.Orchestrator,
	planPrj plantypes.Project,
	presenter *clioutput.ConsolePresenter,
) (awsSessionReady bool, err error) {
	regErr := deployinit.RegisterProviders(ctx, orchestrator, orchestrator.Project)
	if regErr == nil {
		return true, nil
	}
	if opts.DryRun && cloudbootstrap.IsDryRunAWSSessionSkippable(regErr) {
		return false, nil
	}
	sty := presenter.Styles()
	failCtx := cloudbootstrap.SessionFailureContextFromPlan(planPrj, "")
	if cloudbootstrap.WriteSessionFailure(presenter, sty, failCtx, regErr) {
		return false, clioutput.Displayed(regErr)
	}
	return false, regErr
}

func buildDeployExecutionPlan(o *deploy.Orchestrator, awsSessionReady, dryRun bool) (*planner.ExecutionPlan, bool, error) {
	var audit networkFoundationAuditFunc
	if awsSessionReady {
		audit = deployNetworkFoundationAudit(o)
	}
	return buildDeployExecutionPlanWithAudit(o, awsSessionReady, dryRun, audit)
}

type networkFoundationAuditFunc func(context.Context) (*planner.NetworkFoundationAuditResult, error)

func buildDeployExecutionPlanWithAudit(
	o *deploy.Orchestrator,
	awsSessionReady, dryRun bool,
	audit networkFoundationAuditFunc,
) (*planner.ExecutionPlan, bool, error) {
	localOpts := planner.ExecutionPlanOptions{Mode: planner.PlanModeLocal}
	if !awsSessionReady {
		plan, err := o.BuildExecutionPlan(localOpts)
		return plan, true, err
	}
	deployOpts := planner.ExecutionPlanOptions{
		Mode:                   planner.PlanModeDeploy,
		NetworkFoundationAudit: audit,
	}
	plan, err := o.BuildExecutionPlan(deployOpts)
	if err == nil {
		return plan, false, nil
	}
	if !dryRun {
		return nil, false, err
	}
	plan, fallbackErr := o.BuildExecutionPlan(localOpts)
	if fallbackErr != nil {
		return nil, true, fallbackErr
	}
	return plan, true, nil
}

func shouldWarnNetworkEdgeDelete(diff *planner.DiffResult) bool {
	return diff != nil && diff.Network.ToDeleteEdge != nil
}

func shouldWarnNetworkEdgeDNS(diff *planner.DiffResult) bool {
	if diff == nil || diff.Network.ToCreateEdge == nil {
		return false
	}
	if diff.Network.ToCreateFoundation != nil {
		return false
	}
	return diff.Network.ToDeleteEdge != nil ||
		diff.Network.ToCreateEdge.Plan.Edge.OnDeploy == common.ActionCreate
}

// An untested discovered alternative requires an explicit exact type, even with --yes.
func validateStagingAcceptance(selected, accepted string) error {
	selected, accepted = strings.TrimSpace(selected), strings.TrimSpace(accepted)
	if selected == "" {
		return fmt.Errorf("model staging worker type was not resolved")
	}
	if accepted != "" && accepted != selected {
		return fmt.Errorf("accepted model staging type %s does not match proposed type %s; review the new selection", accepted, selected)
	}
	if !staginginstance.IsPreferred(selected) && accepted != selected {
		return fmt.Errorf("model staging would use %s; review regional pricing and rerun with --accept-staging-type %s (required even with --yes)", selected, selected)
	}
	return nil
}
