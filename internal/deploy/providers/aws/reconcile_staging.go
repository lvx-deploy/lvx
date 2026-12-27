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
	"encoding/json"
	"fmt"
	"io"
	"time"

	"lvx-deploy/internal/awsapierr"
	"lvx-deploy/internal/defaults"
	"lvx-deploy/internal/deploy/providers/aws/artifacts"
	"lvx-deploy/internal/deploy/providers/aws/workers/imagebuild"
	"lvx-deploy/internal/deploy/providers/aws/workers/shared"
	"lvx-deploy/internal/staging/cloudwatch"
	"lvx-deploy/internal/types/common"
	"lvx-deploy/internal/types/state"

	awssdk "github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/ec2"
	"github.com/aws/aws-sdk-go-v2/service/s3"
)

const workerHeartbeatStaleAfter = 10 * time.Minute

// ReconcileProjectStaging reads the S3 queue files, progress files, manifests,
// ECR state, and worker liveness to update the project state in place.
func (p *Provider) ReconcileProjectStaging(ctx context.Context, stateProj *state.Project) error {
	if defaults.E2EStubImageBuildFailureEnabled() {
		return nil
	}
	if stateProj.Provider.AWS == nil {
		return nil
	}
	bucket := stateProj.Provider.AWS.Storage.BucketName
	if bucket == "" {
		return nil // bucket not provisioned yet
	}

	region := stateProj.Provider.AWS.Region
	if region == "" {
		region = p.Region()
	}
	if region == "" {
		return nil
	}

	s3Client := s3.NewFromConfig(p.config, func(opts *s3.Options) {
		opts.Region = region
	})
	ec2Client := ec2.NewFromConfig(p.config, func(opts *ec2.Options) {
		opts.Region = region
	})

	now := time.Now().UTC()
	artifactMgr := p.artifactManager()

	if err := p.reconcileModelStaging(ctx, stateProj, s3Client, artifactMgr, bucket, region, now); err != nil {
		return err
	}
	if err := p.reconcileImageBuild(ctx, stateProj, s3Client, ec2Client, artifactMgr, bucket, region, now); err != nil {
		return err
	}

	reconcileIntegratedModelPlaceholders(stateProj)
	return nil
}

// reconcileModelStaging reconciles the model staging queue into stateProj.Models.
func (p *Provider) reconcileModelStaging(
	ctx context.Context,
	stateProj *state.Project,
	s3Client shared.S3API,
	artifactMgr *artifacts.Manager,
	bucket, region string,
	now time.Time,
) error {
	queue, _, err := shared.ReadQueue(ctx, s3Client, bucket, defaults.S3KeyModelStagingQueue)
	if err != nil {
		return fmt.Errorf("reconcile: failed to read model staging queue: %w", err)
	}
	if queue == nil {
		// No queue yet: still run READY integrity / recovery promotion against S3.
		for i := range stateProj.Models {
			m := &stateProj.Models[i]
			if err := p.reconcileModelWithoutTask(ctx, s3Client, artifactMgr, m, bucket, now); err != nil {
				return err
			}
			m.Staging.UpdatedAt = &now
		}
		return nil
	}

	if changed, err := p.reconcileDeadWorkerOnQueue(ctx, queue, region); err != nil {
		return fmt.Errorf("reconcile: failed to check model worker liveness: %w", err)
	} else if changed {
		_, _ = shared.WriteQueue(ctx, s3Client, bucket, defaults.S3KeyModelStagingQueue, queue, "")
	}

	if err := promoteReadyQueuedModelTasks(ctx, s3Client, bucket, queue); err != nil {
		return fmt.Errorf("reconcile: failed to promote ready model staging tasks: %w", err)
	}

	// Update worker snapshot in state.
	ensureAWSTempEC2Workers(stateProj)

	for i := range stateProj.Models {
		m := &stateProj.Models[i]
		task := findTaskByModelID(queue, m.ID)
		if task == nil {
			if err := p.reconcileModelWithoutTask(ctx, s3Client, artifactMgr, m, bucket, now); err != nil {
				return err
			}
			m.Staging.UpdatedAt = &now
			continue
		}

		// Always copy task-level metadata regardless of status.
		m.Staging.TaskID = task.ID
		m.Staging.QueueURI = modelStagingQueueURI(bucket)
		if task.Destination.S3 != nil {
			m.Staging.Destination = *task.Destination.S3
		}
		if task.StartedAt != nil {
			m.Staging.StartedAt = task.StartedAt
		}
		if task.Phase != "" {
			m.Staging.Phase = task.Phase
		}

		switch task.Status {
		case common.StagingTaskStatusSucceeded:
			present, err := modelManifestPresent(ctx, s3Client, bucket, m.ID)
			if err != nil {
				return fmt.Errorf("reconcile: failed to check model manifest for %s: %w", m.ID, err)
			}
			if present {
				progressKey := defaults.ModelStagingProgressKey(m.ID)
				prog, err := readStagingProgress(ctx, s3Client, bucket, progressKey)
				if err != nil {
					return fmt.Errorf("reconcile: failed to read model staging progress for %s: %w", m.ID, err)
				}
				applyModelReadyState(m, task, bucket, prog, now)
				_ = artifactMgr.ReclaimEphemeral(ctx, bucket, common.ComponentKindModel, m.ID)
			} else {
				m.Status = state.ModelStatusError
				m.Staging.Status = common.StagingTaskStatusFailed
				m.Staging.Error = &common.StagingError{
					Message:   "task succeeded but manifest missing",
					Retryable: true,
				}
			}

		case common.StagingTaskStatusFailed:
			m.Status = state.ModelStatusError
			m.Staging.Error = task.Error
			if queue.Worker != nil && queue.Worker.LogGroupName != "" {
				if m.Staging.Error == nil {
					m.Staging.Error = &common.StagingError{}
				}
				m.Staging.Error.Message = cloudwatch.AppendLogLinkSuffix(m.Staging.Error.Message, region, task, queue.Worker)
			}

		case common.StagingTaskStatusCancelled:
			m.Status = state.ModelStatusError
			m.Staging.Status = common.StagingTaskStatusCancelled
			m.Staging.Error = task.Error
			if queue.Worker != nil && queue.Worker.LogGroupName != "" {
				if m.Staging.Error == nil {
					m.Staging.Error = &common.StagingError{}
				}
				m.Staging.Error.Message = cloudwatch.AppendLogLinkSuffix(m.Staging.Error.Message, region, task, queue.Worker)
			}

		case common.StagingTaskStatusRunning, common.StagingTaskStatusQueued:
			present, err := modelManifestPresent(ctx, s3Client, bucket, m.ID)
			if err != nil {
				return fmt.Errorf("reconcile: failed to check model manifest for %s: %w", m.ID, err)
			}
			if present {
				nowUTC := time.Now().UTC()
				task.Status = common.StagingTaskStatusSucceeded
				task.CompletedAt = &nowUTC
				task.UpdatedAt = &nowUTC
				task.Error = nil
				progressKey := defaults.ModelStagingProgressKey(m.ID)
				prog, err := readStagingProgress(ctx, s3Client, bucket, progressKey)
				if err != nil {
					return fmt.Errorf("reconcile: failed to read model staging progress for %s: %w", m.ID, err)
				}
				applyModelReadyState(m, task, bucket, prog, nowUTC)
				_ = artifactMgr.ReclaimEphemeral(ctx, bucket, common.ComponentKindModel, m.ID)
				break
			}
			m.Status = state.ModelStatusStaging
			m.Staging.Error = nil
			if task.Status == common.StagingTaskStatusRunning {
				// Copy progress from the per-model progress file.
				progressKey := defaults.ModelStagingProgressKey(m.ID)
				prog, err := readStagingProgress(ctx, s3Client, bucket, progressKey)
				if err == nil && prog != nil {
					m.Staging.Progress = *prog
				}
			}

			if queue.Worker != nil && queue.Worker.InstanceID != "" &&
				(task.Status == common.StagingTaskStatusRunning || task.Status == common.StagingTaskStatusQueued) {
				heartbeatKey := defaults.ModelWorkerHeartbeatKey(queue.Worker.ID)
				stale, checkErr := p.isWorkerStale(ctx, s3Client, bucket, region, queue.Worker, heartbeatKey)
				if checkErr != nil {
					return fmt.Errorf("reconcile: failed to check model worker liveness: %w", checkErr)
				}
				if stale {
					if task.Status == common.StagingTaskStatusRunning {
						task.Status = common.StagingTaskStatusFailed
						task.Error = &common.StagingError{
							Message:   "worker heartbeat stale and instance not running",
							Retryable: true,
						}
						m.Status = state.ModelStatusError
						m.Staging.Error = task.Error
						if queue.Worker != nil && queue.Worker.LogGroupName != "" {
							m.Staging.Error.Message = cloudwatch.AppendLogLinkSuffix(m.Staging.Error.Message, region, task, queue.Worker)
						}
					} else {
						queue.Worker = nil
					}
					// Best-effort: patch the queue in S3 (empty ETag = unconditional write).
					_, _ = shared.WriteQueue(ctx, s3Client, bucket, defaults.S3KeyModelStagingQueue, queue, "")
				}
			}
		}

		m.Staging.UpdatedAt = &now
	}

	// Clear the worker snapshot once all tasks have reached a terminal state.
	if allTasksTerminal(queue) {
		deleteWorkerHeartbeat(ctx, s3Client, bucket, defaults.ModelWorkerHeartbeatKey(queue.ID))
		queue.Worker = nil
	}
	normalizeStagingQueue(queue)
	_, _ = shared.WriteQueue(ctx, s3Client, bucket, defaults.S3KeyModelStagingQueue, queue, "")
	stateProj.Provider.AWS.TempEC2Workers.ModelStaging = queueForState(queue)

	return nil
}

// reconcileImageBuild reconciles per-image build tasks into stateProj.Images.
func (p *Provider) reconcileImageBuild(
	ctx context.Context,
	stateProj *state.Project,
	s3Client shared.S3API,
	ec2Client imagebuild.EC2API,
	artifactMgr *artifacts.Manager,
	bucket, region string,
	now time.Time,
) error {
	for i := range stateProj.Images {
		simg := &stateProj.Images[i]

		task, err := imagebuild.ReadBuildTask(ctx, s3Client, bucket, simg.ID)
		if err != nil {
			return fmt.Errorf("reconcile: failed to read build task for image %s: %w", simg.ID, err)
		}
		if task == nil {
			if simg.Status == state.ImageStatusReady && simg.Build.Destination.AMIID != "" {
				continue
			}
			simg.Build.UpdatedAt = &now
			continue
		}

		if err := p.reconcileModelFromImageBuild(ctx, s3Client, bucket, stateProj, task, now); err != nil {
			return err
		}

		if simg.Build.Worker != nil && simg.Build.Worker.InstanceID != "" {
			if changed, err := p.reconcileUnresponsiveImageBuildWorkerForImage(
				ctx, s3Client, bucket, region, simg.ID, simg.Build.Worker, task, now,
			); err != nil {
				return fmt.Errorf("reconcile: failed to check build worker responsiveness for %s: %w", simg.ID, err)
			} else if changed {
				_ = imagebuild.WriteBuildTask(ctx, s3Client, bucket, simg.ID, task)
				simg.Build.Worker = nil
			}

			if simg.Build.Worker != nil && !workerLaunchGraceActive(now, simg.Build.Worker) {
				liveID, err := p.findLiveWorker(ctx, region, simg.Build.Worker.InstanceID)
				if err != nil {
					return fmt.Errorf("reconcile: failed to check build worker liveness for %s: %w", simg.ID, err)
				}
				if liveID == "" {
					if task.Status == common.StagingTaskStatusRunning {
						task.Status = common.StagingTaskStatusFailed
						task.Error = &common.StagingError{Message: shared.DeadWorkerRunningTaskMessage, Retryable: true}
						task.UpdatedAt = &now
						_ = imagebuild.WriteBuildTask(ctx, s3Client, bucket, simg.ID, task)
					}
					simg.Build.Worker = nil
				}
			}
		}

		simg.Build.Progress = task.Progress

		switch task.Status {
		case common.StagingTaskStatusSucceeded:
			ready, err := imageBuildIsReady(ctx, ec2Client, task)
			if err != nil {
				return fmt.Errorf("reconcile: failed to check AMI for image %s: %w", simg.ID, err)
			}
			if ready {
				simg.Status = state.ImageStatusReady
				simg.Build.Status = common.StagingTaskStatusSucceeded
				simg.Build.Phase = common.StagingPhaseCompleted
				simg.Build.CompletedAt = task.CompletedAt
				simg.Build.Error = nil
				simg.Build.Worker = nil
				_ = artifactMgr.ReclaimEphemeral(ctx, bucket, common.ComponentKindImage, simg.ID)
			} else {
				simg.Status = state.ImageStatusError
				simg.Build.Status = common.StagingTaskStatusFailed
				simg.Build.Error = &common.StagingError{
					Message:   "task succeeded but launch image not found",
					Retryable: true,
				}
			}

		case common.StagingTaskStatusFailed:
			simg.Status = state.ImageStatusError
			simg.Build.Status = common.StagingTaskStatusFailed
			simg.Build.Error = task.Error
			worker := simg.Build.Worker
			simg.Build.Worker = nil
			if worker != nil && worker.LogGroupName != "" {
				if simg.Build.Error == nil {
					simg.Build.Error = &common.StagingError{}
				}
				simg.Build.Error.Message = cloudwatch.AppendLogLinkSuffix(simg.Build.Error.Message, region, task, worker)
			}

		case common.StagingTaskStatusCancelled:
			simg.Status = state.ImageStatusError
			simg.Build.Status = common.StagingTaskStatusCancelled
			simg.Build.Error = task.Error
			simg.Build.Worker = nil

		case common.StagingTaskStatusRunning, common.StagingTaskStatusQueued:
			ready, err := imageBuildIsReady(ctx, ec2Client, task)
			if err != nil {
				return fmt.Errorf("reconcile: failed to check AMI for image %s: %w", simg.ID, err)
			}
			if ready {
				nowUTC := time.Now().UTC()
				task.Status = common.StagingTaskStatusSucceeded
				task.CompletedAt = &nowUTC
				task.UpdatedAt = &nowUTC
				task.Error = nil
				_ = imagebuild.WriteBuildTask(ctx, s3Client, bucket, simg.ID, task)
				simg.Status = state.ImageStatusReady
				simg.Build.Status = common.StagingTaskStatusSucceeded
				simg.Build.Phase = common.StagingPhaseCompleted
				simg.Build.CompletedAt = task.CompletedAt
				simg.Build.Error = nil
				simg.Build.Worker = nil
				_ = artifactMgr.ReclaimEphemeral(ctx, bucket, common.ComponentKindImage, simg.ID)
				break
			}
			simg.Status = state.ImageStatusBuilding
			simg.Build.Status = task.Status
			simg.Build.Phase = task.Phase
			simg.Build.Error = nil

			if simg.Build.Worker != nil && simg.Build.Worker.InstanceID != "" {
				heartbeatKey := defaults.ImageBuildWorkerHeartbeatKey(simg.ID)
				payload, heartbeatAt, hbErr := readWorkerHeartbeat(ctx, s3Client, bucket, heartbeatKey)
				if hbErr != nil {
					return fmt.Errorf("reconcile: failed to read build worker heartbeat for %s: %w", simg.ID, hbErr)
				}
				applyWorkerHeartbeat(simg.Build.Worker, payload, heartbeatAt)

				stale, checkErr := p.isWorkerStale(ctx, s3Client, bucket, region, simg.Build.Worker, heartbeatKey)
				if checkErr != nil {
					return fmt.Errorf("reconcile: failed to check build worker liveness for %s: %w", simg.ID, checkErr)
				}
				if stale && task.Status == common.StagingTaskStatusRunning {
					task.Status = common.StagingTaskStatusFailed
					task.Error = &common.StagingError{
						Message:   "worker heartbeat stale and instance not running",
						Retryable: true,
					}
					task.UpdatedAt = &now
					_ = imagebuild.WriteBuildTask(ctx, s3Client, bucket, simg.ID, task)
					simg.Status = state.ImageStatusError
					simg.Build.Error = task.Error
					if simg.Build.Worker.LogGroupName != "" {
						simg.Build.Error.Message = cloudwatch.AppendLogLinkSuffix(simg.Build.Error.Message, region, task, simg.Build.Worker)
					}
					simg.Build.Worker = nil
				}
			}
		}

		imagebuild.CheckBuildAttempt(simg, task)
		simg.Build.TaskID = task.ID
		if task.Destination.AMI != nil {
			imagebuild.SyncImageBuildDestination(simg, task.Destination.AMI)
		}
		if task.StartedAt != nil {
			simg.Build.StartedAt = task.StartedAt
		}
		if task.Status == common.StagingTaskStatusSucceeded || task.Status == common.StagingTaskStatusFailed {
			deleteWorkerHeartbeat(ctx, s3Client, bucket, defaults.ImageBuildWorkerHeartbeatKey(simg.ID))
		}
		simg.Build.UpdatedAt = &now
	}

	return nil
}

// deleteWorkerHeartbeat best-effort removes the worker liveness object from S3.
func deleteWorkerHeartbeat(ctx context.Context, client shared.S3API, bucket, key string) {
	if bucket == "" || key == "" {
		return
	}
	_, _ = client.DeleteObject(ctx, &s3.DeleteObjectInput{
		Bucket: awssdk.String(bucket),
		Key:    awssdk.String(key),
	})
}

// isWorkerStale returns true when the worker's S3 heartbeat file is older than
// workerHeartbeatStaleAfter AND the EC2 instance is no longer running.
// If the heartbeat object does not exist it is treated as time.Time{} (always stale age-wise).
func (p *Provider) isWorkerStale(
	ctx context.Context,
	s3Client shared.S3API,
	bucket, region string,
	worker *common.StagingWorkerSnapshot,
	heartbeatKey string,
) (bool, error) {
	if workerLaunchGraceActive(time.Now().UTC(), worker) {
		return false, nil
	}
	var lastHeartbeat time.Time

	headOut, err := s3Client.HeadObject(ctx, &s3.HeadObjectInput{
		Bucket: awssdk.String(bucket),
		Key:    awssdk.String(heartbeatKey),
	})
	if err == nil && headOut.LastModified != nil {
		lastHeartbeat = *headOut.LastModified
	}
	// 404 / NoSuchKey → lastHeartbeat remains zero → always "stale"

	if time.Since(lastHeartbeat) <= workerHeartbeatStaleAfter {
		return false, nil // heartbeat is recent; worker is alive
	}

	// Heartbeat is stale - confirm EC2 instance is actually gone.
	liveID, err := p.findLiveWorker(ctx, region, worker.InstanceID)
	if err != nil {
		return false, fmt.Errorf("failed to check EC2 instance %s: %w", worker.InstanceID, err)
	}
	return liveID == "", nil
}

// findTaskByModelID returns a pointer to the StagingTask in the queue whose ModelID
// matches the given model ID, or nil if not found.
func findTaskByModelID(queue *common.StagingQueue, modelID string) *common.StagingTask {
	for i := range queue.Tasks {
		if queue.Tasks[i].ModelID == modelID {
			return &queue.Tasks[i]
		}
	}
	return nil
}

// readStagingProgress fetches and decodes a StagingProgress JSON file from S3.
// Returns (nil, nil) when the object does not exist.
func readStagingProgress(ctx context.Context, client shared.S3API, bucket, key string) (*common.StagingProgress, error) {
	out, err := client.GetObject(ctx, &s3.GetObjectInput{
		Bucket: awssdk.String(bucket),
		Key:    awssdk.String(key),
	})
	if err != nil {
		if awsapierr.HasCode(err, "NoSuchKey") || awsapierr.HasCode(err, "NotFound") {
			return nil, nil
		}
		return nil, fmt.Errorf("failed to read staging progress at %s: %w", key, err)
	}
	defer out.Body.Close()

	body, err := io.ReadAll(out.Body)
	if err != nil {
		return nil, fmt.Errorf("failed to read staging progress body: %w", err)
	}

	var prog common.StagingProgress
	if err := json.Unmarshal(body, &prog); err != nil {
		return nil, fmt.Errorf("failed to decode staging progress JSON: %w", err)
	}
	return &prog, nil
}

// ensureAWSTempEC2Workers ensures the AWS provider block exists on state.
func ensureAWSTempEC2Workers(stateProj *state.Project) {
	if stateProj.Provider.AWS == nil {
		stateProj.Provider.AWS = &state.ProviderAWS{}
	}
}

// allTasksTerminal reports whether every task in the queue is in a terminal state
// (SUCCEEDED, FAILED, or CANCELLED). A queue with no tasks is considered terminal.
func allTasksTerminal(queue *common.StagingQueue) bool {
	for _, t := range queue.Tasks {
		switch t.Status {
		case common.StagingTaskStatusSucceeded,
			common.StagingTaskStatusFailed,
			common.StagingTaskStatusCancelled:
			// terminal - keep checking
		default:
			return false
		}
	}
	return true
}
