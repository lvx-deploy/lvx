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

package modelstaging

import (
	"context"
	"errors"
	"fmt"
	"time"

	"lvx-deploy/internal/defaults"
	"lvx-deploy/internal/deploy"
	"lvx-deploy/internal/deploy/deployment"
	"lvx-deploy/internal/deploy/providers/aws/workers/shared"
	"lvx-deploy/internal/types"
	"lvx-deploy/internal/types/common"
	"lvx-deploy/internal/types/plan"
	"lvx-deploy/internal/types/state"
)

// Dependencies are the resource-specific operations used by the model staging lifecycle.
type Dependencies struct {
	Project              *types.Project
	Region               func() string
	S3Client             func(string) shared.S3API
	FilterModels         func(context.Context, shared.S3API, string, []plan.Model, []state.Model) ([]plan.Model, error)
	ResetUnready         func(context.Context, shared.S3API, string, *common.StagingQueue) error
	PromoteReady         func(context.Context, shared.S3API, string, *common.StagingQueue) error
	FindLiveWorker       func(context.Context, string, string) (string, error)
	WorkerGraceActive    func(time.Time, *common.StagingWorkerSnapshot) bool
	FailDeadWorker       func(*common.StagingQueue)
	NormalizeQueue       func(*common.StagingQueue)
	OverlayProgress      func(context.Context, shared.S3API, string, *common.StagingQueue)
	HuggingFaceSecretARN func() string
	LaunchWorker         func(context.Context, string, string, string, string, *state.WorkerInfra, *deployment.ModelStagingWorkerLaunchHooks) (string, string, string, *state.WorkerInfra, error)
}

// ModelStager owns the project-scoped model staging lifecycle.
type ModelStager struct{ deps Dependencies }

// New constructs a stager with resource-specific AWS dependencies.
func New(deps Dependencies) *ModelStager { return &ModelStager{deps: deps} }

// EnsureModelStagingQueue reads (or creates) the project-level model staging queue on S3,
// enqueues tasks for models that are not yet staged, and launches a project-scoped EC2
// staging worker if one is not already running and work is pending.
//
// stateModels supplies lvx-state readiness; S3 manifest is used only for integrity and
// recovery (skip re-download when deliverables already exist).
//
// A nil return means there are no models requiring staging.
func (m *ModelStager) EnsureModelStagingQueue(
	ctx context.Context,
	bucket string,
	stagingSubnetID string,
	models []plan.Model,
	stateModels []state.Model,
	existingInfra *state.WorkerInfra,
	opts *deploy.StagingQueueOptions,
) (*common.StagingQueue, *state.WorkerInfra, error) {
	if len(models) == 0 {
		return nil, nil, nil
	}

	launchWorker := true
	if opts != nil {
		launchWorker = opts.LaunchWorker
	}

	region := m.deps.Region()
	if region == "" {
		return nil, nil, fmt.Errorf("project AWS region is not configured")
	}

	s3Client := m.deps.S3Client(region)

	var resultInfra *state.WorkerInfra

	const maxConflictRetries = 3
	for attempt := 1; attempt <= maxConflictRetries; attempt++ {
		queue, etag, err := shared.ReadQueue(ctx, s3Client, bucket, defaults.S3KeyModelStagingQueue)
		if err != nil {
			return nil, nil, fmt.Errorf("failed to read model staging queue: %w", err)
		}

		if queue == nil {
			now := time.Now().UTC()
			queue = &common.StagingQueue{
				Version:   1,
				ID:        ProjectModelWorkerID(m.deps.Project.ID),
				Type:      common.StagingTaskTypeModel,
				Tasks:     []common.StagingTask{},
				CreatedAt: &now,
			}
		}

		modelsToEnqueue, err := m.deps.FilterModels(ctx, s3Client, bucket, models, stateModels)
		if err != nil {
			return nil, nil, fmt.Errorf("failed to check model staging readiness: %w", err)
		}

		EnsureModelTasks(queue, modelsToEnqueue, bucket, launchWorker)
		if err := m.deps.PromoteReady(ctx, s3Client, bucket, queue); err != nil {
			return nil, nil, fmt.Errorf("failed to reconcile ready model staging tasks: %w", err)
		}
		if launchWorker {
			if err := m.deps.ResetUnready(ctx, s3Client, bucket, queue); err != nil {
				return nil, nil, fmt.Errorf("failed to verify model staging readiness: %w", err)
			}
		}

		// Verify whether a previously-recorded worker instance is still alive.
		if queue.Worker != nil && queue.Worker.InstanceID != "" {
			if !m.deps.WorkerGraceActive(time.Now().UTC(), queue.Worker) {
				liveID, err := m.deps.FindLiveWorker(ctx, region, queue.Worker.InstanceID)
				if err != nil {
					return nil, nil, fmt.Errorf("failed to check staging worker liveness: %w", err)
				}
				if liveID == "" {
					m.deps.FailDeadWorker(queue)
					queue.Worker = nil
				}
			}
		}

		// Launch a new worker when there are pending tasks and no running worker.
		if launchWorker && queue.Worker == nil && AnyTaskQueued(queue) {
			if stagingSubnetID == "" {
				return nil, nil, fmt.Errorf("staging subnet ID is required to launch model staging worker")
			}
			subnetID := stagingSubnetID
			hfSecretARN := m.deps.HuggingFaceSecretARN()
			if m.deps.Project.Credentials.HuggingFace.Configured() && hfSecretARN == "" {
				return nil, nil, fmt.Errorf(
					"Hugging Face credentials are configured but the Secrets Manager secret is not deployed; run `lvx deploy` to create credentials before staging models",
				)
			}
			var instanceID, logGroupName, logStreamName string
			var launchedInfra *state.WorkerInfra
			var launchHooks *deployment.ModelStagingWorkerLaunchHooks
			if opts != nil {
				launchHooks = opts.WorkerLaunch
			}
			instanceID, logGroupName, logStreamName, launchedInfra, err = m.deps.LaunchWorker(ctx, bucket, region, subnetID, hfSecretARN, existingInfra, launchHooks)
			if err != nil {
				return nil, nil, fmt.Errorf("failed to launch project staging worker: %w", err)
			}
			resultInfra = launchedInfra

			now := time.Now().UTC()
			instanceType := m.deps.Project.ModelStagingWorkerType
			if instanceType == "" {
				instanceType = defaults.EC2TempWorkerInstanceTypeModelStaging
			}
			queue.Worker = &common.StagingWorkerSnapshot{
				ID:            ProjectModelWorkerID(m.deps.Project.ID),
				Type:          common.StagingTaskTypeModel,
				Status:        common.StagingWorkerStatusRunning,
				Provider:      "aws",
				InstanceID:    instanceID,
				InstanceType:  instanceType,
				QueueURI:      fmt.Sprintf("s3://%s/%s", bucket, defaults.S3KeyModelStagingQueue),
				LogGroupName:  logGroupName,
				LogStreamName: logStreamName,
				LaunchedAt:    &now,
			}
		}

		now := time.Now().UTC()
		queue.UpdatedAt = &now
		m.deps.NormalizeQueue(queue)

		_, writeErr := shared.WriteQueue(ctx, s3Client, bucket, defaults.S3KeyModelStagingQueue, queue, etag)
		if writeErr == nil {
			m.deps.OverlayProgress(ctx, s3Client, bucket, queue)
			return queue, resultInfra, nil
		}
		if !errors.Is(writeErr, shared.ErrQueueConflict) || attempt == maxConflictRetries {
			return nil, nil, fmt.Errorf("failed to write model staging queue: %w", writeErr)
		}
		// ETag conflict - re-read and retry.
	}

	return nil, nil, fmt.Errorf("failed to write model staging queue after %d retries", maxConflictRetries)
}
