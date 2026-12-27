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

package staging

import (
	"context"
	"errors"
	"io"

	"lvx-deploy/internal/clioutput"
	"lvx-deploy/internal/clioutput/styles"
	"lvx-deploy/internal/cloudbootstrap"
	"lvx-deploy/internal/inferencefix"
	"lvx-deploy/internal/repository"
	plantypes "lvx-deploy/internal/types/plan"
	"lvx-deploy/internal/types/state"
)

func runStaging(ctx context.Context) (err error) {
	ctx, release, err := repository.BeginMutation(ctx, repository.FromContext(ctx))
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, release()) }()

	presenter := clioutput.ConsoleFromContext(ctx)
	sty := presenter.Styles()
	cliSession := clioutput.AsSession(presenter)

	repo := repository.FromContext(ctx)
	statePrj, planPrj, err := repo.ReadBothProjects()
	if err != nil {
		return err
	}

	page := clioutput.NewCompactPage(cliSession)
	if err := page.Start(clioutput.CommandHeaderFromProjects(sty, "Staging", planPrj, statePrj)); err != nil {
		return err
	}

	page.Note(clioutput.ResolvingAWSCredentialsLine())
	awsSession, err := cloudbootstrap.OpenAWSSession(ctx, repo)
	if err != nil {
		failCtx := cloudbootstrap.SessionFailureContextFromPlan(planPrj, "Staging")
		failCtx.HeaderAlreadyShown = true
		if cloudbootstrap.WriteSessionFailure(presenter, sty, failCtx, err) {
			return clioutput.Displayed(err)
		}
		return err
	}

	session, err := newAWSStagingSessionFromOpen(ctx, awsSession, repo)
	if err != nil {
		return err
	}

	page.Note(clioutput.ReconcilingStagingQueuesLine())
	defer inferencefix.Observe(ctx, repo, session.state.Images, true)()
	if err := session.reconcileAndSave(ctx); err != nil {
		return err
	}

	body := FormatStagingStatus(sty, session.state, session.project.Assets.Images, true, stagingVerbose)
	return page.Finish(body)
}

// renderStagingStatus writes the full staging document in one block (tests).
func renderStagingStatus(ctx context.Context, stateProject state.Project, planImages []plantypes.Image) error {
	cp := clioutput.ConsoleFromContext(ctx)
	return cp.Write(FormatStagingStatus(cp.Styles(), stateProject, planImages, false, false))
}

// printStagingText writes a human-readable staging status to w (tests).
func printStagingText(w io.Writer, stateProject state.Project, sty *styles.Styles) {
	_, _ = io.WriteString(w, FormatStagingStatus(sty, stateProject, nil, false, false))
}
