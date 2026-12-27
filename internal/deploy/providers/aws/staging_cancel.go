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
	"errors"
	"fmt"
	"lvx-deploy/internal/deploy/providers/aws/workers/imagebuild"
	"lvx-deploy/internal/deploy/providers/aws/workers/shared"
	"strings"
	"time"

	"lvx-deploy/internal/defaults"
	"lvx-deploy/internal/deploy"
	"lvx-deploy/internal/types/common"
	"lvx-deploy/internal/types/state"

	"github.com/aws/aws-sdk-go-v2/service/s3"
)

const stagingUserCancelMessage = "staging cancelled by user"

const idleImageBuildCancelMessage = "no worker was running"

// CancelStaging stops in-flight model staging or image build work immediately.
func (p *Provider) CancelStaging(
	ctx context.Context,
	stateProj *state.Project,
	selection deploy.StagingCancelSelection,
) (*deploy.StagingCancelResult, error) {
	if stateProj == nil || stateProj.Provider.AWS == nil {
		return nil, fmt.Errorf("aws project state is required to cancel staging")
	}

	if selection.All {
		if err := p.DrainStagingWorkers(ctx, stateProj); err != nil {
			return nil, err
		}
		return &deploy.StagingCancelResult{All: true}, nil
	}

	awsState := stateProj.Provider.AWS
	region := strings.TrimSpace(awsState.Region)
	if region == "" {
		region = p.Region()
	}
	if region == "" {
		return nil, fmt.Errorf("aws region is required to cancel staging")
	}

	bucket := strings.TrimSpace(awsState.Storage.BucketName)
	if bucket == "" {
		return nil, fmt.Errorf("project staging bucket is not provisioned yet")
	}

	s3Client := p.stagingQueueS3Client(region)
	now := time.Now().UTC()

	result := &deploy.StagingCancelResult{}
	var terminateIDs []string

	if len(selection.ModelIDs) > 0 {
		outcomes, workerID, note, err := p.cancelQueueStagingBatch(
			ctx, s3Client, bucket, defaults.S3KeyModelStagingQueue,
			common.ComponentKindModel, selection.ModelIDs, stagingUserCancelMessage, now,
		)
		if err != nil {
			return nil, err
		}
		result.Outcomes = append(result.Outcomes, outcomes...)
		if workerID != "" {
			terminateIDs = appendUniqueInstanceID(terminateIDs, workerID)
		}
		if note != "" {
			result.Notes = append(result.Notes, note)
		}
	}

	for _, imageID := range selection.ImageIDs {
		outcome, workerID, err := p.cancelImageBuildStaging(ctx, s3Client, bucket, stateProj, imageID, stagingUserCancelMessage, now)
		result.Outcomes = append(result.Outcomes, outcome)
		if err != nil {
			return nil, err
		}
		if workerID != "" {
			terminateIDs = appendUniqueInstanceID(terminateIDs, workerID)
		}
	}

	if len(terminateIDs) > 0 {
		if err := p.terminateStagingWorkerInstances(ctx, region, terminateIDs); err != nil {
			return nil, err
		}
		result.TerminatedInstances = append(result.TerminatedInstances, terminateIDs...)
	}

	return result, nil
}

func (p *Provider) stagingQueueS3Client(region string) shared.S3QueueAPI {
	if p.modelQueueS3ClientFn != nil {
		return p.modelQueueS3ClientFn(region)
	}
	return s3.NewFromConfig(p.config, func(opts *s3.Options) {
		opts.Region = region
	})
}

func (p *Provider) cancelQueueStagingBatch(
	ctx context.Context,
	s3Client shared.S3QueueAPI,
	bucket, queueKey string,
	kind common.ComponentKind,
	assetIDs []string,
	message string,
	now time.Time,
) ([]deploy.StagingCancelOutcome, string, string, error) {
	want := make(map[string]struct{}, len(assetIDs))
	for _, id := range assetIDs {
		want[id] = struct{}{}
	}

	const maxConflictRetries = 5
	for attempt := 1; attempt <= maxConflictRetries; attempt++ {
		outcomes := make([]deploy.StagingCancelOutcome, 0, len(assetIDs))
		for _, id := range assetIDs {
			outcomes = append(outcomes, deploy.StagingCancelOutcome{
				Kind:    kind,
				AssetID: id,
				Result:  deploy.StagingCancelOutcomeSkipped,
				Message: "no active staging job",
			})
		}

		queue, etag, err := shared.ReadQueue(ctx, s3Client, bucket, queueKey)
		if err != nil {
			return nil, "", "", fmt.Errorf("failed to read staging queue %s: %w", queueKey, err)
		}
		if queue == nil {
			return outcomes, "", "", nil
		}

		cancelledSet := make(map[string]struct{})
		var anyRunningCancelled bool
		changed := false
		for i := range queue.Tasks {
			assetID := queueAssetID(&queue.Tasks[i], kind)
			if assetID == "" {
				continue
			}
			if _, ok := want[assetID]; !ok {
				continue
			}
			switch queue.Tasks[i].Status {
			case common.StagingTaskStatusQueued, common.StagingTaskStatusRunning:
				if queue.Tasks[i].Status == common.StagingTaskStatusRunning {
					anyRunningCancelled = true
				}
				markStagingTaskCancelled(&queue.Tasks[i], message, now)
				cancelledSet[assetID] = struct{}{}
				changed = true
			default:
			}
		}

		for i := range outcomes {
			if _, ok := cancelledSet[outcomes[i].AssetID]; ok {
				outcomes[i].Result = deploy.StagingCancelOutcomeCancelled
				outcomes[i].Message = ""
			}
		}

		var workerID string
		if anyRunningCancelled && queue.Worker != nil && queue.Worker.InstanceID != "" {
			workerID = queue.Worker.InstanceID
			queue.Worker = nil
			changed = true
		}

		var note string
		if anyRunningCancelled {
			remaining := countRemainingQueuedTasks(queue, kind, cancelledSet)
			if remaining > 0 {
				note = fmt.Sprintf("%d other %s(s) still queued - run `lvx deploy` to restart staging", remaining, kind)
			}
		}

		if !changed {
			return outcomes, "", note, nil
		}
		normalizeActiveStagingQueue(queue)
		if _, err := shared.WriteQueue(ctx, s3Client, bucket, queueKey, queue, etag); err != nil {
			if errors.Is(err, shared.ErrQueueConflict) && attempt < maxConflictRetries {
				continue
			}
			return nil, "", "", fmt.Errorf("failed to update staging queue %s after %d attempt(s): %w", queueKey, attempt, err)
		}
		return outcomes, workerID, note, nil
	}

	return nil, "", "", fmt.Errorf("failed to update staging queue %s after %d attempts", queueKey, maxConflictRetries)
}

func (p *Provider) cancelImageBuildStaging(
	ctx context.Context,
	s3Client shared.S3QueueAPI,
	bucket string,
	stateProj *state.Project,
	imageID, message string,
	now time.Time,
) (deploy.StagingCancelOutcome, string, error) {
	outcome := deploy.StagingCancelOutcome{
		Kind:    common.ComponentKindImage,
		AssetID: imageID,
		Result:  deploy.StagingCancelOutcomeSkipped,
		Message: "no active build job",
	}

	task, err := imagebuild.ReadBuildTask(ctx, s3Client, bucket, imageID)
	if err != nil {
		return outcome, "", fmt.Errorf("failed to read build task for %s: %w", imageID, err)
	}
	if task == nil || (task.Status != common.StagingTaskStatusQueued && task.Status != common.StagingTaskStatusRunning) {
		if stateProj != nil && markIdleImageBuildCancelled(stateProj, imageID, now) {
			outcome.Result = deploy.StagingCancelOutcomeCancelled
			outcome.Message = idleImageBuildCancelMessage
			return outcome, "", nil
		}
		return outcome, "", nil
	}

	markStagingTaskCancelled(task, message, now)
	if err := imagebuild.WriteBuildTask(ctx, s3Client, bucket, imageID, task); err != nil {
		return outcome, "", fmt.Errorf("failed to cancel build task for %s: %w", imageID, err)
	}

	outcome.Result = deploy.StagingCancelOutcomeCancelled
	outcome.Message = ""

	var workerID string
	for i := range stateProj.Images {
		if stateProj.Images[i].ID != imageID {
			continue
		}
		if stateProj.Images[i].Build.Worker != nil && stateProj.Images[i].Build.Worker.InstanceID != "" {
			workerID = stateProj.Images[i].Build.Worker.InstanceID
		}
		stateProj.Images[i].Build.Worker = nil
		break
	}

	return outcome, workerID, nil
}

func queueAssetID(task *common.StagingTask, kind common.ComponentKind) string {
	if task == nil {
		return ""
	}
	switch kind {
	case common.ComponentKindModel:
		return task.ModelID
	default:
		return ""
	}
}

func countRemainingQueuedTasks(queue *common.StagingQueue, kind common.ComponentKind, cancelled map[string]struct{}) int {
	if queue == nil {
		return 0
	}
	count := 0
	for _, task := range queue.Tasks {
		if task.Status != common.StagingTaskStatusQueued {
			continue
		}
		assetID := queueAssetID(&task, kind)
		if assetID == "" {
			continue
		}
		if _, ok := cancelled[assetID]; ok {
			continue
		}
		count++
	}
	return count
}

func markIdleImageBuildsCancelled(stateProj *state.Project, now time.Time) {
	if stateProj == nil {
		return
	}
	for i := range stateProj.Images {
		markIdleImageBuildCancelled(stateProj, stateProj.Images[i].ID, now)
	}
}

func markIdleImageBuildCancelled(stateProj *state.Project, imageID string, now time.Time) bool {
	if stateProj == nil {
		return false
	}
	for i := range stateProj.Images {
		simg := &stateProj.Images[i]
		if simg.ID != imageID || simg.Status != state.ImageStatusBuilding || state.ImageBuildActive(*simg) {
			continue
		}
		simg.Status = state.ImageStatusError
		simg.Build.Status = common.StagingTaskStatusCancelled
		simg.Build.Worker = nil
		simg.Build.Error = &common.StagingError{
			Message:   idleImageBuildCancelMessage,
			Retryable: true,
		}
		simg.Build.UpdatedAt = &now
		return true
	}
	return false
}

func markStagingTaskCancelled(task *common.StagingTask, message string, now time.Time) {
	if task == nil {
		return
	}
	task.Status = common.StagingTaskStatusCancelled
	task.Error = &common.StagingError{
		Message:   message,
		Retryable: true,
	}
	task.UpdatedAt = &now
}

func cancelAllNonTerminalQueueTasks(queue *common.StagingQueue, message string, now time.Time) bool {
	if queue == nil {
		return false
	}
	changed := false
	for i := range queue.Tasks {
		switch queue.Tasks[i].Status {
		case common.StagingTaskStatusQueued, common.StagingTaskStatusRunning:
			markStagingTaskCancelled(&queue.Tasks[i], message, now)
			changed = true
		default:
		}
	}
	return changed
}
