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
	"strings"
	"time"

	"lvx-deploy/internal/id"
	"lvx-deploy/internal/staging/cloudwatch"
	"lvx-deploy/internal/types/common"
	"lvx-deploy/internal/types/plan"
	"lvx-deploy/internal/types/state"
)

// StartImageBuildAttempt records the beginning of a worker attempt.
func StartImageBuildAttempt(task *common.StagingTask, img plan.Image, now time.Time) {
	task.Attempt++
	if task.Attempt < 1 {
		task.Attempt = 1
	}
	task.Status = common.StagingTaskStatusRunning
	task.Phase = common.StagingPhaseWarming
	task.StartedAt = &now
	task.UpdatedAt = &now
	task.LogStreamName = cloudwatch.ImageBuildLogStream(img.Name, img.ID, task.Attempt)
	task.Progress = common.StagingProgress{Phase: common.StagingPhaseWarming}
}

// TaskNeedsWorker reports whether a build task still requires a worker.
func TaskNeedsWorker(task *common.StagingTask) bool {
	if task == nil {
		return false
	}
	return task.Status == common.StagingTaskStatusQueued ||
		(task.Status == common.StagingTaskStatusRunning && task.Destination.AMI != nil && task.Destination.AMI.AMIID == "" && task.Destination.AMI.PendingAMIID == "")
}

// CheckBuildAttempt drops stale evidence if another worker attempt took over.
func CheckBuildAttempt(si *state.Image, task *common.StagingTask) {
	in, dest := si.Build.Inputs, task.Destination.AMI
	if in == nil {
		return
	}
	if task.ID != si.Build.TaskID || task.ImageID != si.ID || task.ModelID != si.ModelID ||
		task.Attempt != in.Attempt || dest == nil || dest.Fingerprint != in.Fingerprint || dest.InstanceType != in.InstanceType {
		si.Build.Inputs = nil
		si.Build.Recovery = nil
	}
}

// ApplyBuildTaskToImage reconciles worker task progress into observed image state.
func ApplyBuildTaskToImage(si *state.Image, task *common.StagingTask, bucket, region string, now time.Time) {
	if si == nil || task == nil {
		return
	}
	CheckBuildAttempt(si, task)
	si.Build.TaskID = task.ID
	si.Build.Status = task.Status
	si.Build.Phase = task.Phase
	si.Build.Progress = task.Progress
	si.Build.Error = task.Error
	if task.StartedAt != nil {
		si.Build.StartedAt = task.StartedAt
	}
	if task.CompletedAt != nil {
		si.Build.CompletedAt = task.CompletedAt
	}
	if task.Destination.AMI != nil {
		SyncImageBuildDestination(si, task.Destination.AMI)
	}
	switch task.Status {
	case common.StagingTaskStatusSucceeded:
		si.Status = state.ImageStatusReady
		si.Build.Worker = nil
	case common.StagingTaskStatusFailed, common.StagingTaskStatusCancelled:
		si.Status = state.ImageStatusError
		if si.Build.Worker != nil && si.Build.Worker.LogGroupName != "" {
			if si.Build.Error == nil {
				si.Build.Error = &common.StagingError{}
			}
			si.Build.Error.Message = cloudwatch.AppendLogLinkSuffix(si.Build.Error.Message, region, task, si.Build.Worker)
		}
	case common.StagingTaskStatusRunning, common.StagingTaskStatusQueued:
		si.Status = state.ImageStatusBuilding
	default:
		si.Status = state.ImageStatusBuilding
	}
	si.Build.UpdatedAt = &now
}

// SyncImageBuildDestination copies a completed build destination into image state.
func SyncImageBuildDestination(image *state.Image, destination *common.StagingDestinationAMI) {
	if image == nil || destination == nil {
		return
	}
	amiID := destination.AMIID
	if amiID == "" {
		amiID = destination.PendingAMIID
	}
	image.Build.Destination = state.ImageDestination{
		Provider:            destination.Provider,
		AMIID:               amiID,
		RootSnapshotIDs:     append([]string(nil), destination.RootSnapshotIDs...),
		Fingerprint:         destination.Fingerprint,
		BuiltAt:             destination.BuiltAt,
		ModelAcquisition:    destination.ModelAcquisition,
		ContainerPort:       destination.ContainerPort,
		ListenPort:          destination.ListenPort,
		ContainerHealthPath: destination.ContainerHealthPath,
		LaunchCommand:       destination.LaunchCommand,
	}
	if destination.BundleName != "" {
		image.BundleName = destination.BundleName
	}
}

// BuildTaskFromState reconstructs a build task from observed image state.
func BuildTaskFromState(si state.Image) common.StagingTask {
	dest := common.StagingDestinationAMI{
		Provider:            si.Build.Destination.Provider,
		AMIID:               si.Build.Destination.AMIID,
		RootSnapshotIDs:     append([]string(nil), si.Build.Destination.RootSnapshotIDs...),
		Fingerprint:         si.Build.Destination.Fingerprint,
		BuiltAt:             si.Build.Destination.BuiltAt,
		ContainerPort:       si.Build.Destination.ContainerPort,
		ContainerHealthPath: si.Build.Destination.ContainerHealthPath,
		LaunchCommand:       si.Build.Destination.LaunchCommand,
		InstanceType:        si.InstanceType,
	}
	return common.StagingTask{
		ID:      si.Build.TaskID,
		Type:    common.StagingTaskTypeImageBuild,
		Status:  si.Build.Status,
		Phase:   si.Build.Phase,
		ImageID: si.ID,
		ModelID: si.ModelID,
		Destination: common.StagingTaskDestination{
			Type: common.StagingDestinationTypeAMI,
			AMI:  &dest,
		},
		StartedAt:   si.Build.StartedAt,
		CompletedAt: si.Build.CompletedAt,
	}
}

// NewBuildTask creates a queued image build task from the resolved image.
func NewBuildTask(
	projectID string,
	img plan.Image,
	bucket, region, registryURI string,
	stateModels []state.Model,
) (*common.StagingTask, error) {
	modelByID := make(map[string]state.Model, len(stateModels))
	for _, m := range stateModels {
		modelByID[m.ID] = m
	}

	stateModel, hasStateModel := modelByID[img.ModelID]

	dest, err := BuildImageAMIDestination(ImageBuildDestinationParams{
		ProjectID:     projectID,
		Image:         img,
		Bucket:        bucket,
		Region:        region,
		RegistryURI:   registryURI,
		StateModel:    stateModel,
		HasStateModel: hasStateModel,
	})
	if err != nil {
		return nil, err
	}
	now := time.Now().UTC()
	return &common.StagingTask{
		ID:      id.NewTaskID(),
		Type:    common.StagingTaskTypeImageBuild,
		Status:  common.StagingTaskStatusQueued,
		Phase:   common.StagingPhasePending,
		ImageID: img.ID,
		ModelID: img.ModelID,
		Destination: common.StagingTaskDestination{
			Type: common.StagingDestinationTypeAMI,
			AMI:  &dest,
		},
		CreatedAt: &now,
		UpdatedAt: &now,
	}, nil
}

func E2eStubFailedImageBuilds(images []plan.Image, stateImages []state.Image) []state.Image {
	updated := append([]state.Image(nil), stateImages...)
	index := make(map[string]int, len(updated))
	for i := range updated {
		index[updated[i].ID] = i
	}
	now := time.Now().UTC()
	for _, image := range images {
		i, ok := index[image.ID]
		if !ok {
			updated = append(updated, state.Image{
				Component: state.Component{ID: image.ID, Name: image.Name},
				ModelID:   image.ModelID,
			})
			i = len(updated) - 1
			index[image.ID] = i
		}
		failed := &updated[i]
		failed.Status = state.ImageStatusError
		failed.Build.Status = common.StagingTaskStatusFailed
		failed.Build.Error = &common.StagingError{
			Code:    "image_build.container_exited",
			Summary: "inference container exited with code 1 (OOM-killed: no)",
			Message: "inference container stopped before becoming healthy No launch image was created.",
		}
		failed.Build.CompletedAt = &now
		failed.Build.UpdatedAt = &now
		if failed.Build.Worker != nil {
			worker := *failed.Build.Worker
			failed.Build.Worker = &worker
			failed.Build.Worker.Status = common.StagingWorkerStatusStopped
			failed.Build.Worker.StoppedAt = &now
			failed.Build.Worker.UpdatedAt = &now
		}
	}
	return updated
}

func ImagePlanArchitecture(img plan.Image) string {
	if img.Resolved == nil {
		return ""
	}
	return strings.TrimSpace(img.Resolved.Architecture)
}

func ImagePlanAccelerator(img plan.Image) string {
	if img.Resolved == nil {
		return ""
	}
	return strings.TrimSpace(img.Resolved.Accelerator)
}

// MergeImageBuildStateOutput preserves input order when merging build results.
func MergeImageBuildStateOutput(stateImages []state.Image, stateByID map[string]state.Image) []state.Image {
	out := make([]state.Image, 0, len(stateByID))
	for _, si := range stateImages {
		if updated, ok := stateByID[si.ID]; ok {
			out = append(out, updated)
			delete(stateByID, si.ID)
			continue
		}
		out = append(out, si)
	}
	for _, si := range stateByID {
		out = append(out, si)
	}
	return out
}
