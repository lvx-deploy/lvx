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

package aws

import (
	"context"
	"fmt"
	"lvx-deploy/internal/deploy/providers/aws/workers/modelstaging"
	"lvx-deploy/internal/deploy/providers/aws/workers/shared"
	"time"

	"lvx-deploy/internal/defaults"
	"lvx-deploy/internal/deploy/providers/aws/artifacts"
	"lvx-deploy/internal/types/common"
	"lvx-deploy/internal/types/plan"
	"lvx-deploy/internal/types/state"
)

// filterModelsNeedingStaging returns plan models that still need a staging task enqueued.
//
// Readiness for skipping is state-first (modelReadyInState). S3 manifest presence is only
// used as integrity (READY but missing deliverable → re-enqueue) or recovery (not READY
// but deliverable already present → skip re-download; reconcile will promote).
func (p *Provider) filterModelsNeedingStaging(
	ctx context.Context,
	s3Client shared.S3API,
	bucket string,
	models []plan.Model,
	stateModels []state.Model,
) ([]plan.Model, error) {
	if len(models) == 0 {
		return nil, nil
	}
	stateMap := make(map[string]state.Model, len(stateModels))
	for _, sm := range stateModels {
		stateMap[sm.ID] = sm
	}
	out := make([]plan.Model, 0, len(models))
	for _, model := range models {
		if model.OnDeploy == common.ActionDelete || model.Resolved == nil {
			continue
		}
		sm, hasState := stateMap[model.ID]
		present, err := modelManifestPresent(ctx, s3Client, bucket, model.ID)
		if err != nil {
			return nil, err
		}
		if hasState && modelReadyInState(&sm) {
			if present {
				continue // state READY + integrity OK
			}
			out = append(out, model) // READY but deliverable missing → re-stage
			continue
		}
		if present {
			// Recovery only: deliverables exist; reconcileModelWithoutTask will promote.
			// This is not readiness - it avoids re-downloading while state catches up.
			continue
		}
		out = append(out, model)
	}
	return out, nil
}

// modelReadyInState reports whether lvx-state considers the model staged and READY
// with usable destination metadata. This is the orchestrator readiness oracle.
func modelReadyInState(m *state.Model) bool {
	if m == nil || m.Status != state.ModelStatusReady {
		return false
	}
	d := m.Staging.Destination
	if d.URI != "" {
		return true
	}
	if d.BucketName != "" && d.Prefix != "" {
		return true
	}
	return d.ManifestKey != ""
}

func demoteModelReadyMissingManifest(m *state.Model) {
	m.Status = state.ModelStatusError
	m.Staging.Status = common.StagingTaskStatusFailed
	m.Staging.Error = &common.StagingError{
		Message:   "model marked READY but manifest missing",
		Retryable: true,
	}
}

func ptrECRDestination(dest common.StagingDestinationECR) *common.StagingDestinationECR {
	return &dest
}

func modelStagingQueueURI(bucket string) string {
	return fmt.Sprintf("s3://%s/%s", bucket, defaults.S3KeyModelStagingQueue)
}

func applyModelReadyState(
	m *state.Model,
	task *common.StagingTask,
	bucket string,
	prog *common.StagingProgress,
	now time.Time,
) {
	m.Status = state.ModelStatusReady
	m.Staging.Status = common.StagingTaskStatusSucceeded
	m.Staging.Error = nil
	m.Staging.QueueURI = modelStagingQueueURI(bucket)
	m.Staging.Destination = modelstaging.BuildModelS3Destination(bucket, m.ID)

	if task != nil {
		if task.ID != "" {
			m.Staging.TaskID = task.ID
		}
		if task.Destination.S3 != nil {
			m.Staging.Destination = *task.Destination.S3
		}
		if task.StartedAt != nil {
			m.Staging.StartedAt = task.StartedAt
		}
		if task.CompletedAt != nil {
			m.Staging.CompletedAt = task.CompletedAt
		}
		if task.Phase != "" {
			m.Staging.Phase = task.Phase
		}
	}

	if prog != nil {
		m.Staging.Progress = *prog
	}
	if m.Staging.Phase == "" {
		if m.Staging.Progress.Phase != "" {
			m.Staging.Phase = m.Staging.Progress.Phase
		} else {
			m.Staging.Phase = common.StagingPhaseCompleted
		}
	}
	if m.Staging.CompletedAt == nil {
		if prog != nil && prog.UpdatedAt != nil {
			completedAt := *prog.UpdatedAt
			m.Staging.CompletedAt = &completedAt
		} else {
			m.Staging.CompletedAt = &now
		}
	}
}

// reconcileModelWithoutTask handles models with no queue task:
//   - READY + missing manifest → demote (integrity)
//   - READY + manifest OK → no-op
//   - not READY + manifest present → promote (recovery / backfill after queue prune)
func (p *Provider) reconcileModelWithoutTask(
	ctx context.Context,
	s3Client shared.S3API,
	artifactMgr *artifacts.Manager,
	m *state.Model,
	bucket string,
	now time.Time,
) error {
	present, err := modelManifestPresent(ctx, s3Client, bucket, m.ID)
	if err != nil {
		return fmt.Errorf("reconcile: failed to check model manifest for %s: %w", m.ID, err)
	}

	if m.Status == state.ModelStatusReady {
		if present {
			return nil
		}
		demoteModelReadyMissingManifest(m)
		return nil
	}

	if !present {
		return nil
	}

	progressKey := defaults.ModelStagingProgressKey(m.ID)
	prog, err := readStagingProgress(ctx, s3Client, bucket, progressKey)
	if err != nil {
		return fmt.Errorf("reconcile: failed to read model staging progress for %s: %w", m.ID, err)
	}
	applyModelReadyState(m, nil, bucket, prog, now)
	_ = artifactMgr.ReclaimEphemeral(ctx, bucket, common.ComponentKindModel, m.ID)
	return nil
}

// promoteReadyQueuedModelTasks marks QUEUED/RUNNING tasks SUCCEEDED when the manifest already exists.
func promoteReadyQueuedModelTasks(
	ctx context.Context,
	s3Client shared.S3API,
	bucket string,
	queue *common.StagingQueue,
) error {
	if queue == nil {
		return nil
	}
	now := time.Now().UTC()
	for i := range queue.Tasks {
		task := &queue.Tasks[i]
		if task.ModelID == "" {
			continue
		}
		switch task.Status {
		case common.StagingTaskStatusQueued, common.StagingTaskStatusRunning:
		default:
			continue
		}
		present, err := modelManifestPresent(ctx, s3Client, bucket, task.ModelID)
		if err != nil {
			return err
		}
		if !present {
			continue
		}
		task.Status = common.StagingTaskStatusSucceeded
		task.CompletedAt = &now
		task.UpdatedAt = &now
		task.Error = nil
		task.Phase = "COMPLETED"
		task.Progress = common.StagingProgress{
			Phase:   "COMPLETED",
			Percent: 100,
		}
	}
	return nil
}
