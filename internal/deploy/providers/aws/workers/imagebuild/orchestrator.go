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

package imagebuild

import (
	"context"
	"fmt"
	"strings"
	"time"

	"lvx-deploy/internal/defaults"
	"lvx-deploy/internal/deploy"
	"lvx-deploy/internal/deploy/deployment"
	"lvx-deploy/internal/deploy/providers/aws/workers/shared"
	"lvx-deploy/internal/ec2offer"
	"lvx-deploy/internal/ec2quota"
	"lvx-deploy/internal/inferencefix"
	"lvx-deploy/internal/types"
	"lvx-deploy/internal/types/common"
	"lvx-deploy/internal/types/plan"
	"lvx-deploy/internal/types/state"
)

// Dependencies supplies the resource-specific operations for image-build orchestration.
type Dependencies struct {
	Project                *types.Project
	Region                 func() string
	S3Client               func(string) shared.S3API
	EC2Client              func(string) EC2API
	EnsureAuth             func(context.Context, shared.S3API, string, []string, *deploy.LvxAuthUploadHooks) (deploy.LvxAuthBinaryResult, error)
	EnsureCacheRule        func(context.Context, string, bool) error
	RegistryURI            func(string) (string, error)
	FilterImages           func(context.Context, EC2API, []plan.Image, []state.Model, []state.Image) ([]plan.Image, error)
	ReadTask               func(context.Context, shared.S3QueueAPI, string, string) (*common.StagingTask, error)
	WriteTask              func(context.Context, shared.S3QueueAPI, string, string, *common.StagingTask) error
	PromoteTask            func(context.Context, EC2API, *common.StagingTask) (bool, error)
	WorkerGraceActive      func(time.Time, *common.StagingWorkerSnapshot) bool
	FindLiveWorker         func(context.Context, string, string) (string, error)
	ReconcileWorker        func(context.Context, shared.S3API, string, string, string, *common.StagingWorkerSnapshot, *common.StagingTask, time.Time) (bool, error)
	DockerHubRequiredError func() error
	HuggingFaceSecretARN   func() string
	LaunchWorker           func(context.Context, string, string, string, string, string, string, *state.WorkerInfra, *common.StagingTask) (string, string, string, *state.WorkerInfra, error)
	MarkLaunchFailed       func(*common.StagingTask, error, time.Time)
}

// ImageBuilder owns the project-scoped image-build lifecycle.
type ImageBuilder struct{ deps Dependencies }

// New constructs a builder with resource-specific AWS dependencies.
func New(deps Dependencies) *ImageBuilder { return &ImageBuilder{deps: deps} }

// EnsureImageBuilds writes per-image build tasks, launches one EC2 worker per
// image that needs building, and returns updated image state.
func (m *ImageBuilder) EnsureImageBuilds(
	ctx context.Context,
	bucket string,
	stagingSubnetID string,
	dockerHubSecret string,
	images []plan.Image,
	stateImages []state.Image,
	stateModels []state.Model,
	existingInfra *state.WorkerInfra,
	opts *deploy.ImageBuildOptions,
) ([]state.Image, *state.WorkerInfra, error) {
	if len(images) == 0 {
		return stateImages, nil, nil
	}
	if defaults.E2EStubImageBuildFailureEnabled() {
		return E2eStubFailedImageBuilds(images, stateImages), existingInfra, nil
	}

	launchWorkers := true
	if opts != nil {
		launchWorkers = opts.LaunchWorkers
	}

	region := m.deps.Region()
	if region == "" {
		return nil, nil, fmt.Errorf("project AWS region is not configured")
	}

	s3Client := m.deps.S3Client(region)
	ec2Client := m.deps.EC2Client(region)

	if launchWorkers {
		var authHooks *deploy.LvxAuthUploadHooks
		if opts != nil {
			authHooks = opts.LvxAuthUpload
		}
		authArchitectures, err := deploy.RequiredLvxAuthArchitectures(images)
		if err != nil {
			return nil, nil, fmt.Errorf("resolve lvx-auth binary architecture: %w", err)
		}
		if _, err := m.deps.EnsureAuth(ctx, s3Client, bucket, authArchitectures, authHooks); err != nil {
			return nil, nil, fmt.Errorf("upload lvx-auth binaries for launch image bake: %w", err)
		}
		if strings.TrimSpace(dockerHubSecret) != "" {
			if err := m.deps.EnsureCacheRule(ctx, dockerHubSecret, false); err != nil {
				return nil, nil, fmt.Errorf("ensure ECR pull-through cache rule: %w", err)
			}
		}
	}

	stateByID := deployment.IndexStateImages(stateImages)
	registryURI, err := m.deps.RegistryURI(region)
	if err != nil {
		return nil, nil, fmt.Errorf("resolve ECR registry URI: %w", err)
	}
	toBuild, err := m.deps.FilterImages(ctx, ec2Client, images, stateModels, stateImages)
	if err != nil {
		return nil, nil, fmt.Errorf("failed to check image build readiness: %w", err)
	}

	var resultInfra *state.WorkerInfra
	now := time.Now().UTC()

	for _, img := range toBuild {
		si, ok := stateByID[img.ID]
		if !ok {
			si = state.Image{
				Component: state.Component{
					Name: img.Name,
					ID:   img.ID,
					Meta: img.Meta,
				},
				ModelID:      img.ModelID,
				InstanceType: img.InstanceType,
				Architecture: ImagePlanArchitecture(img),
				Accelerator:  ImagePlanAccelerator(img),
				BundleName:   img.Resolved.BundleName,
				Status:       state.ImageStatusBuilding,
			}
		} else if si.BundleName == "" && img.Resolved != nil {
			si.BundleName = img.Resolved.BundleName
		}

		task, err := m.deps.ReadTask(ctx, s3Client, bucket, img.ID)
		if err != nil {
			return nil, nil, fmt.Errorf("failed to read build task for %s: %w", img.ID, err)
		}

		if launchWorkers && si.Status == state.ImageStatusError && (si.Build.Destination.AMIID != "" || len(si.Build.Destination.RootSnapshotIDs) > 0) {
			return nil, nil, fmt.Errorf("image %s has retained build artifacts. Run lvx image delete %s and lvx deploy to clean up before creating a new image", img.ID, img.ID)
		}
		var recovery *state.ImageBuildRecovery
		if task == nil {
			task, err = NewBuildTask(m.deps.Project.ID, img, bucket, region, registryURI, stateModels)
			if err != nil {
				return nil, nil, fmt.Errorf("prepare build task for %s: %w", img.ID, err)
			}
			if err := m.deps.WriteTask(ctx, s3Client, bucket, img.ID, task); err != nil {
				return nil, nil, fmt.Errorf("failed to write build task for %s: %w", img.ID, err)
			}
		} else if launchWorkers &&
			(task.Status == common.StagingTaskStatusFailed || task.Status == common.StagingTaskStatusCancelled) {
			if task.Destination.AMI != nil {
				amiID := strings.TrimSpace(task.Destination.AMI.AMIID)
				if amiID == "" {
					amiID = strings.TrimSpace(task.Destination.AMI.PendingAMIID)
				}
				if len(task.Destination.AMI.RootSnapshotIDs) > 0 && amiID == "" {
					return nil, nil, fmt.Errorf("image %s has snapshots from a failed build. Clean up with lvx image delete %s and lvx deploy before creating a new image", img.ID, img.ID)
				}
				if amiID != "" {
					return nil, nil, fmt.Errorf("image %s has a failed build with registered launch image %s; run lvx image delete %s and lvx deploy to clean it up before creating a new image", img.ID, amiID, img.ID)
				}
			}
			// Validate the new command before discarding failure evidence. Never
			// launch a retry using a stale destination if resolution failed.
			refreshed, err := NewBuildTask(m.deps.Project.ID, img, bucket, region, registryURI, stateModels)
			if err != nil {
				return nil, nil, fmt.Errorf("refresh build task for %s: %w", img.ID, err)
			}
			recovery = inferencefix.FailedAttempt(si, task)
			shared.RequeueStagingTaskForRetry(task)
			task.Destination = refreshed.Destination
			task.ModelID = refreshed.ModelID
			if err := m.deps.WriteTask(ctx, s3Client, bucket, img.ID, task); err != nil {
				return nil, nil, fmt.Errorf("failed to requeue build task for %s: %w", img.ID, err)
			}
		}

		if ready, err := m.deps.PromoteTask(ctx, ec2Client, task); err != nil {
			return nil, nil, err
		} else if ready {
			if err := m.deps.WriteTask(ctx, s3Client, bucket, img.ID, task); err != nil {
				return nil, nil, fmt.Errorf("failed to persist promoted build task for %s: %w", img.ID, err)
			}
		}

		if si.Build.Worker != nil && si.Build.Worker.InstanceID != "" {
			if !m.deps.WorkerGraceActive(now, si.Build.Worker) {
				liveID, err := m.deps.FindLiveWorker(ctx, region, si.Build.Worker.InstanceID)
				if err != nil {
					return nil, nil, fmt.Errorf("failed to check build worker liveness for %s: %w", img.ID, err)
				}
				if liveID == "" {
					if task.Status == common.StagingTaskStatusRunning {
						task.Status = common.StagingTaskStatusFailed
						task.Error = &common.StagingError{Message: shared.DeadWorkerRunningTaskMessage, Retryable: true}
						task.UpdatedAt = &now
						_ = m.deps.WriteTask(ctx, s3Client, bucket, img.ID, task)
					}
					si.Build.Worker = nil
				}
			}
		}

		if changed, err := m.deps.ReconcileWorker(
			ctx, s3Client, bucket, region, img.ID, si.Build.Worker, task, now,
		); err != nil {
			return nil, nil, fmt.Errorf("failed to check build worker responsiveness for %s: %w", img.ID, err)
		} else if changed {
			_ = m.deps.WriteTask(ctx, s3Client, bucket, img.ID, task)
			si.Build.Worker = nil
		}

		needsWorker := TaskNeedsWorker(task)
		hasWorker := si.Build.Worker != nil && strings.TrimSpace(si.Build.Worker.InstanceID) != ""
		if launchWorkers && needsWorker && !hasWorker {
			if dockerHubSecret == "" {
				return nil, nil, m.deps.DockerHubRequiredError()
			}
			if ImageBuildTaskNeedsHFToken(task) {
				hfSecretARN := m.deps.HuggingFaceSecretARN()
				if m.deps.Project != nil && m.deps.Project.Credentials.HuggingFace.Configured() && hfSecretARN == "" {
					return nil, nil, fmt.Errorf("Hugging Face credentials secret is required for image build model acquisition")
				}
			}
			if stagingSubnetID == "" {
				return nil, nil, fmt.Errorf("staging subnet ID is required to launch image build worker")
			}
			instanceType := img.InstanceType
			if instanceType == "" && task.Destination.AMI != nil {
				instanceType = task.Destination.AMI.InstanceType
			}
			if instanceType == "" {
				instanceType = ec2offer.DefaultGPU.Type
			}
			architecture := ImagePlanArchitecture(img)
			if architecture == "" {
				return nil, nil, fmt.Errorf("image %q has no CPU architecture; run lvx image edit %s --instance-type <type> so it is resolved again", img.ID, img.ID)
			}

			// Reserve the attempt and its log stream before EC2 can read the task.
			// Go owns attempt numbering; the worker consumes this assignment.
			si.InstanceType = instanceType
			StartImageBuildAttempt(task, img, now)
			si.Build.Inputs = inferencefix.Inputs(img, task.Attempt)
			si.Build.Recovery = recovery
			si.Build.TaskID = task.ID
			if err := m.deps.WriteTask(ctx, s3Client, bucket, img.ID, task); err != nil {
				return nil, nil, fmt.Errorf("failed to start build attempt for %s: %w", img.ID, err)
			}
			instanceID, logGroupName, logStreamName, launchedInfra, err := m.deps.LaunchWorker(
				ctx, bucket, region, stagingSubnetID, img.ID, instanceType, architecture, existingInfra, task,
			)
			if err != nil {
				if launchedInfra != nil {
					resultInfra = launchedInfra
				}
				m.deps.MarkLaunchFailed(task, err, now)
				_ = m.deps.WriteTask(ctx, s3Client, bucket, img.ID, task)
				ApplyBuildTaskToImage(&si, task, bucket, region, now)
				si.Build.Worker = nil
				stateByID[img.ID] = si
				out := MergeImageBuildStateOutput(stateImages, stateByID)
				return out, resultInfra, ec2quota.BuildWorkerLaunchError(img.ID, region, instanceType, err)
			}
			resultInfra = launchedInfra
			existingInfra = launchedInfra

			si.Build.Worker = &common.StagingWorkerSnapshot{
				ID:            img.ID,
				Type:          common.StagingTaskTypeImageBuild,
				Status:        common.StagingWorkerStatusRunning,
				Provider:      "aws",
				InstanceID:    instanceID,
				InstanceType:  instanceType,
				QueueURI:      fmt.Sprintf("s3://%s/%s", bucket, defaults.ImageBuildTaskKey(img.ID)),
				LogGroupName:  logGroupName,
				LogStreamName: logStreamName,
				LaunchedAt:    &now,
			}
		}

		ApplyBuildTaskToImage(&si, task, bucket, region, now)
		stateByID[img.ID] = si
	}

	return MergeImageBuildStateOutput(stateImages, stateByID), resultInfra, nil
}
