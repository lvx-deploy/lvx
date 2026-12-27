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

package prune

import (
	"context"
	"fmt"
	"strings"

	"lvx-deploy/internal/clioutput"
	"lvx-deploy/internal/clioutput/styles"
	"lvx-deploy/internal/cloudbootstrap"
	"lvx-deploy/internal/orphan"
	orphanaws "lvx-deploy/internal/orphan/aws"
	orphanreport "lvx-deploy/internal/orphan/report"
	"lvx-deploy/internal/repository"
)

func runPrune(ctx context.Context, opts *pruneOptions) error {
	repo := repository.New()
	presenter := clioutput.ConsoleFromContext(ctx)
	sty := presenter.Styles()
	cliSession := clioutput.AsSession(presenter)

	statePrj, planPrj, err := repo.ReadBothProjects()
	if err != nil {
		return err
	}
	page := clioutput.NewCompactPage(cliSession)
	if err := page.Start(clioutput.CommandHeaderFromProjects(sty, "Prune", planPrj, statePrj)); err != nil {
		return err
	}

	page.Note(clioutput.ResolvingAWSCredentialsLine())
	scan, err := orphanreport.OpenScan(ctx, repo)
	if err != nil {
		failCtx := cloudbootstrap.SessionFailureContextFromPlan(planPrj, "Prune")
		failCtx.HeaderAlreadyShown = true
		if cloudbootstrap.WriteSessionFailure(presenter, sty, failCtx, err) {
			return clioutput.Displayed(err)
		}
		return err
	}
	if scan.PostTeardown {
		page.Note(clioutput.PostTeardownOperatorCredentialsLine())
	}

	componentID := strings.TrimSpace(opts.componentID)
	page.Note(clioutput.ScanningManagedResourcesLine(scan.Region))
	result, err := scan.RunOrphanScan(ctx, componentID)
	if err != nil {
		return err
	}

	scanReport, err := orphanreport.FormatPruneScanReport(sty, scan.ProjectName, scan.ProjectID, result.Region, scan.AccountID, componentID, result, true)
	if err != nil {
		return err
	}
	if err := page.Finish(scanReport); err != nil {
		return err
	}
	if result.OrphanCount == 0 {
		return nil
	}

	if !opts.yes {
		var confirmPrompt string
		if componentID != "" {
			confirmPrompt = fmt.Sprintf("Are you sure you want to proceed with deleting orphaned resources for component %s?", componentID)
		} else {
			confirmPrompt = "Are you sure you want to proceed with deleting these orphaned resources?"
		}
		if !presenter.Confirm(confirmPrompt) {
			_ = clioutput.PresentOperationCancelled(presenter)
			return nil
		}
	}

	if err := presenter.Block(orphanreport.FormatSectionDocument(sty, "Deletion", "")); err != nil {
		return err
	}
	if pruneHasSlowDeletes(result.Records) {
		msg := clioutput.DefaultMessageRegistry.Get(clioutput.InfoPruneSlowDeletesHint)
		if err := presenter.Write(clioutput.InfoLine(sty, msg.Details) + "\n"); err != nil {
			return err
		}
	}

	clients := scan.Clients
	cfg := clients.Config
	projectID := scan.ProjectID

	var deleter *orphanaws.Deleter
	if componentID != "" {
		deleter, err = orphanaws.NewDeleter(projectID, componentID, clients.EC2, clients.ELBV2, clients.S3, clients.ASG, clients.IAM, clients.SM)
	} else {
		deleter, err = orphanaws.NewAllDeleter(projectID, clients.EC2, clients.ELBV2, clients.S3, clients.ASG, clients.IAM, clients.SM)
	}
	if err != nil {
		return err
	}
	deleter = deleter.WithACM(clients.ACM).WithHTTPSListenerARN(scan.NetworkResources.HTTPSListenerARN)
	if _, opErr := cloudbootstrap.LoadOperatorAWSConfig(ctx, scan.Profile, cfg.Region); opErr == nil {
		deleter = deleter.WithBootstrapStackDeleter(func(deleteCtx context.Context, stackName string) error {
			return cloudbootstrap.NewCFNStackDeleter().DeleteBootstrapStack(deleteCtx, cloudbootstrap.StackDeleteRequest{
				StackName: stackName,
				Region:    cfg.Region,
				Profile:   scan.Profile,
			})
		})
	}

	total := len(result.Records)
	failureCount := 0
	skipCount := 0
	pendingCount := 0
	lineIdx := 0
	deleter.DeleteEach(ctx, result.Records,
		func(record orphan.Record) {
			lineIdx++
			_ = presenter.Write(orphanreport.FormatPruneDeleteProgressLine(
				lineIdx, total, record.ResourceType, record.ResourceID, pruneSlowDeleteSuffix(record.ResourceType),
			))
		},
		func(r orphanaws.DeleteResult) {
			if r.Skipped {
				lineIdx++
				skipCount++
				_ = presenter.Write(orphanreport.FormatPruneDeleteSkippedLine(
					lineIdx, total, r.Record.ResourceType, r.Record.ResourceID,
				))
				return
			}
			if r.Pending {
				pendingCount++
				_ = presenter.Write(orphanreport.FormatPruneDeletePendingDetail(sty, r.Note))
				return
			}
			if r.Err != nil {
				failureCount++
				_ = presenter.Write(orphanreport.FormatPruneDeleteErrorDetail(sty, r.Err.Error()))
			}
		},
	)

	deletedCount := total - failureCount - skipCount - pendingCount
	detail := clioutput.PruneResultCountsDetail(deletedCount, failureCount, pendingCount, skipCount)
	var resultLabel string
	if failureCount == 0 {
		resultLabel = clioutput.SuccessLine(sty, "COMPLETE")
	} else {
		resultLabel = clioutput.ErrorLine(sty, "COMPLETED WITH ERRORS")
	}
	if err := presenter.Block(orphanreport.FormatPruneResultFooter(sty, resultLabel, detail)); err != nil {
		return err
	}
	if failureCount == 0 && skipCount == 0 && pendingCount == 0 {
		return nil
	}

	if pendingCount > 0 {
		msg := clioutput.DefaultMessageRegistry.Get(clioutput.InfoPrunePendingAsyncHint).Details
		if err := presenter.Block(msg); err != nil {
			return err
		}
	}

	hints := pruneNextStepHints(sty, componentID, failureCount, skipCount, pendingCount)
	if len(hints) > 0 {
		if err := presenter.Block(orphanreport.FormatSectionDocument(sty, "Next Steps", clioutput.JoinPeerCommandHints(hints))); err != nil {
			return err
		}
	}
	return pruneDeletionFailureError(failureCount)
}

// pruneDeletionFailureError makes a partial prune fail at the process level after
// the detailed result and retry guidance have already been displayed.
func pruneDeletionFailureError(failureCount int) error {
	if failureCount <= 0 {
		return nil
	}
	noun := "resources"
	if failureCount == 1 {
		noun = "resource"
	}
	return clioutput.Displayed(fmt.Errorf("failed to delete %d orphaned %s", failureCount, noun))
}

// pruneSlowDeleteResourceTypes are AWS resources whose prune path waits on
// asynchronous teardown (ENIs detaching, LB/NAT deletion, etc.).
var pruneSlowDeleteResourceTypes = map[string]struct{}{
	"nat_gateway":    {},
	"load_balancer":  {},
	"security_group": {},
}

func pruneHasSlowDeletes(records []orphan.Record) bool {
	for _, record := range records {
		if _, ok := pruneSlowDeleteResourceTypes[record.ResourceType]; ok {
			return true
		}
	}
	return false
}

func pruneSlowDeleteSuffix(resourceType string) string {
	if _, ok := pruneSlowDeleteResourceTypes[resourceType]; ok {
		return " (may take a few minutes)"
	}
	return ""
}

func pruneNextStepHints(sty *styles.Styles, componentID string, failureCount, skipCount, pendingCount int) []string {
	if failureCount == 0 && skipCount == 0 && pendingCount == 0 {
		return nil
	}
	_ = sty
	reg := clioutput.DefaultMessageRegistry
	var hints []string
	hints = append(hints, reg.Get(clioutput.InfoPruneReviewAuditHint).Details)
	if componentID != "" {
		hints = append(hints, reg.Get(clioutput.InfoPruneRetryComponentHint, componentID).Details)
	} else {
		hints = append(hints, reg.Get(clioutput.InfoPruneRetryHint).Details)
	}
	return hints
}
