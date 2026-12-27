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
	"fmt"

	"lvx-deploy/internal/cloudbootstrap"
	"lvx-deploy/internal/deploy"
	"lvx-deploy/internal/deploy/providers/aws"
	"lvx-deploy/internal/repository"
	"lvx-deploy/internal/types"
	plantypes "lvx-deploy/internal/types/plan"
	"lvx-deploy/internal/types/state"
)

type awsStagingSession struct {
	provider *aws.Provider
	repo     repository.Repository
	state    state.Project
	plan     plantypes.Project
	project  types.Project
}

func newAWSStagingSession(ctx context.Context) (*awsStagingSession, error) {
	repo := repository.FromContext(ctx)
	awsSession, err := cloudbootstrap.OpenAWSSession(ctx, repo)
	if err != nil {
		return nil, err
	}
	return newAWSStagingSessionFromOpen(ctx, awsSession, repo)
}

func newAWSStagingSessionFromOpen(ctx context.Context, awsSession cloudbootstrap.AWSSession, repo repository.Repository) (*awsStagingSession, error) {
	session := awsSession

	project, err := repository.MergeProjects(session.Plan, session.State)
	if err != nil {
		return nil, err
	}

	awsProvider, err := aws.NewProvider(&project)
	if err != nil {
		return nil, fmt.Errorf("failed to create AWS provider: %w", err)
	}
	if err := awsProvider.Initialize(ctx); err != nil {
		return nil, fmt.Errorf("failed to initialize AWS provider: %w", err)
	}
	if err := awsProvider.Validate(ctx); err != nil {
		return nil, fmt.Errorf("failed to validate AWS credentials: %w", err)
	}

	return &awsStagingSession{
		provider: awsProvider,
		repo:     repo,
		state:    session.State,
		plan:     session.Plan,
		project:  project,
	}, nil
}

func (s *awsStagingSession) reconcileAndSave(ctx context.Context) error {
	if err := s.provider.ReconcileProjectStaging(ctx, &s.state); err != nil {
		return fmt.Errorf("failed to reconcile staging state: %w", err)
	}
	nextPlan := s.plan
	nextPlan.Models = append([]plantypes.Model(nil), nextPlan.Models...)
	nextPlan.Images = append([]plantypes.Image(nil), nextPlan.Images...)
	deploy.ClearStagedOnDeploy(&nextPlan, &s.state)
	if err := repository.Checkpoint(s.repo, s.state, &nextPlan, true); err != nil {
		return fmt.Errorf("failed to save reconciled staging: %w", err)
	}
	s.plan = nextPlan
	return nil
}
