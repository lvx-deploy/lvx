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

package audit

import (
	"context"
	"fmt"

	"lvx-deploy/internal/clioutput"
	"lvx-deploy/internal/cloudbootstrap"
	"lvx-deploy/internal/deploy"
	awsprovider "lvx-deploy/internal/deploy/providers/aws"
	orphanreport "lvx-deploy/internal/orphan/report"
	"lvx-deploy/internal/repository"
	plantypes "lvx-deploy/internal/types/plan"
	"lvx-deploy/internal/types/state"
)

func runAudit(ctx context.Context) error {
	repo := repository.New()
	presenter := clioutput.ConsoleFromContext(ctx)
	sty := presenter.Styles()
	cliSession := clioutput.AsSession(presenter)

	statePrj, planPrj, err := repo.ReadBothProjects()
	if err != nil {
		return err
	}
	page := clioutput.NewCompactPage(cliSession)
	if err := page.Start(clioutput.CommandHeaderFromProjects(sty, "Audit", planPrj, statePrj)); err != nil {
		return err
	}

	page.Note(clioutput.ResolvingAWSCredentialsLine())
	scan, err := orphanreport.OpenScan(ctx, repo)
	if err != nil {
		failCtx := cloudbootstrap.SessionFailureContextFromPlan(planPrj, "Audit")
		failCtx.HeaderAlreadyShown = true
		if cloudbootstrap.WriteSessionFailure(presenter, sty, failCtx, err) {
			return clioutput.Displayed(err)
		}
		return err
	}
	if scan.PostTeardown {
		page.Note(clioutput.PostTeardownOperatorCredentialsLine())
	}

	page.Note(clioutput.ScanningManagedResourcesLine(scan.Region))
	orphanResult, err := scan.RunOrphanScan(ctx, "")
	if err != nil {
		return err
	}

	var staleEntries []deploy.StaleJournalEntry
	if !scan.PostTeardown {
		page.Note(clioutput.CheckingDeployJournalsLine())
		staleEntries, err = scanStaleJournal(ctx, scan.Plan, scan.State)
		if err != nil {
			return err
		}
	}

	report, err := orphanreport.FormatAuditReport(sty, scan.ProjectName, scan.ProjectID, orphanResult.Region, scan.AccountID, orphanResult, staleEntries, true)
	if err != nil {
		return err
	}
	return page.Finish(report)
}

func scanStaleJournal(ctx context.Context, planProject plantypes.Project, stateProject state.Project) ([]deploy.StaleJournalEntry, error) {
	merged, err := repository.MergeProjects(planProject, stateProject)
	if err != nil {
		return nil, err
	}

	provider, err := awsprovider.NewProvider(&merged)
	if err != nil {
		return nil, err
	}
	if err := provider.Initialize(ctx); err != nil {
		return nil, fmt.Errorf("failed to initialize AWS provider for stale journal scan: %w", err)
	}

	return deploy.ScanStaleJournalResources(ctx, provider, &merged)
}
