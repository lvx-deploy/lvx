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

package deploy

import (
	"fmt"
	"lvx-deploy/internal/deploy/deployment"
	"time"

	planformat "lvx-deploy/internal/plan"
	"lvx-deploy/internal/planner"
	"lvx-deploy/internal/types/common"
	"lvx-deploy/internal/types/plan"
	"lvx-deploy/internal/types/state"
)

const dryRunWorkerInstanceID = "dry-run"

func (o *Orchestrator) simulateStagingWatchForGroup(group stagingGroupKind) {
	if o.ExecutionPlan == nil || o.ExecutionPlan.Diff == nil {
		return
	}
	switch group {
	case stagingGroupModel:
		o.simulateModelStagingWatch()
	case stagingGroupImage:
		o.simulateImageBuildWatch()
	}
}

func (o *Orchestrator) simulateModelStagingWorkerLaunch() {
	if o == nil || o.renderer == nil {
		return
	}
	hooks := o.renderer.ModelStagingWorkerLaunchHooks()
	hooks.Start()
	for _, step := range []string{
		deployment.ModelStagingWorkerStepIAM,
		deployment.ModelStagingWorkerStepSG,
		deployment.ModelStagingWorkerStepEC2,
	} {
		hooks.Step(step)
		hooks.Done(step)
	}
	// Dry-run does not choose a subnet; the success line omits one.
	hooks.Launched("", "")
}

func (o *Orchestrator) simulateModelStagingWatch() {
	diff := o.ExecutionPlan.Diff
	if len(diff.Models.ToStage) == 0 {
		return
	}

	names := assetNamesFromModels(diff.Models.ToStage)
	queue := syntheticStagingQueue(common.StagingTaskTypeModel, modelAssetIDs(diff.Models.ToStage), dryRunWorkerInstanceID)

	o.renderer.StartModelStagingWatch()
	o.renderer.UpdateModelStagingWatch(queue.withTaskStatus(common.StagingTaskStatusRunning), names)
	o.renderer.UpdateModelStagingWatch(queue.withTaskStatus(common.StagingTaskStatusSucceeded), names)
	o.renderer.EndStagingWatch()
}

func (o *Orchestrator) simulateImageBuildSubsteps(images []plan.Image) {
	if o == nil || o.renderer == nil || o.ExecutionPlan == nil {
		return
	}
	opts := planformat.SubstepsOptions{
		Diff:    o.ExecutionPlan.Diff,
		Verbose: o.renderer.Verbose(),
	}
	ops := make(map[string]planner.Operation, len(images))
	for _, op := range o.ExecutionPlan.Operations {
		if op.ComponentType != common.ComponentKindImage || op.Action == common.ActionDelete {
			continue
		}
		ops[op.ComponentID] = op
	}
	for _, img := range images {
		op, ok := ops[img.ID]
		if !ok {
			continue
		}
		name := img.Name
		if name == "" {
			name = op.ComponentName
		}
		for _, step := range planformat.SubstepsForOperation(op, opts) {
			if step.Display == "" {
				continue
			}
			o.renderer.SimulateImageBuildStep(img.ID, name, step.Display)
		}
	}
}

func (o *Orchestrator) simulateImageBuildWatch() {
	diff := o.ExecutionPlan.Diff
	if len(diff.Images.ToBuild) == 0 {
		return
	}

	names := assetNamesFromImages(diff.Images.ToBuild)
	building := diff.Images.ToBuild

	o.renderer.StartImageBuildWatch(false)
	o.simulateImageBuildSubsteps(building)
	o.renderer.UpdateImageBuildWatch(
		syntheticImageBuildState(building, state.ImageStatusBuilding, common.StagingTaskStatusRunning),
		building,
		names,
	)
	o.renderer.UpdateImageBuildWatch(
		syntheticImageBuildState(building, state.ImageStatusReady, common.StagingTaskStatusSucceeded),
		building,
		names,
	)
	o.renderer.EndStagingWatch()
}

type syntheticQueue struct {
	*common.StagingQueue
}

func syntheticStagingQueue(taskType common.StagingTaskType, assetIDs []string, workerInstanceID string) syntheticQueue {
	now := time.Now().UTC()
	tasks := make([]common.StagingTask, 0, len(assetIDs))
	for _, assetID := range assetIDs {
		task := common.StagingTask{
			ID:     fmt.Sprintf("%s/001", assetID),
			Type:   taskType,
			Status: common.StagingTaskStatusRunning,
			Phase:  common.StagingPhaseDownloading,
			Progress: common.StagingProgress{
				Phase:   common.StagingPhaseDownloading,
				Percent: 50,
			},
			StartedAt: &now,
		}
		switch taskType {
		case common.StagingTaskTypeModel:
			task.ModelID = assetID
		case common.StagingTaskTypeImageBuild:
			task.ImageID = assetID
		}
		tasks = append(tasks, task)
	}

	return syntheticQueue{
		StagingQueue: &common.StagingQueue{
			Type: taskType,
			Worker: &common.StagingWorkerSnapshot{
				Type:       taskType,
				Status:     common.StagingWorkerStatusRunning,
				InstanceID: workerInstanceID,
				Phase:      common.StagingPhaseBooting,
			},
			Tasks: tasks,
		},
	}
}

func (q syntheticQueue) withTaskStatus(status common.StagingTaskStatus) *common.StagingQueue {
	if q.StagingQueue == nil {
		return nil
	}
	clone := *q.StagingQueue
	clone.Tasks = make([]common.StagingTask, len(q.Tasks))
	copy(clone.Tasks, q.Tasks)
	now := time.Now().UTC()
	for i := range clone.Tasks {
		clone.Tasks[i].Status = status
		if status == common.StagingTaskStatusSucceeded {
			clone.Tasks[i].Phase = common.StagingPhaseCompleted
			clone.Tasks[i].Progress.Phase = common.StagingPhaseCompleted
			clone.Tasks[i].Progress.Percent = 100
			clone.Tasks[i].CompletedAt = &now
		}
	}
	return &clone
}

func syntheticImageBuildState(images []plan.Image, imageStatus state.ImageStatus, buildStatus common.StagingTaskStatus) []state.Image {
	now := time.Now().UTC()
	out := make([]state.Image, 0, len(images))
	for _, img := range images {
		si := state.Image{
			Component: state.Component{ID: img.ID, Name: img.Name},
			Status:    imageStatus,
			Build: state.ImageBuild{
				Status: buildStatus,
				Phase:  common.StagingPhaseDownloading,
				Progress: common.StagingProgress{
					Phase:   common.StagingPhaseDownloading,
					Percent: 50,
				},
				Worker: &common.StagingWorkerSnapshot{
					Type:       common.StagingTaskTypeImageBuild,
					Status:     common.StagingWorkerStatusRunning,
					InstanceID: dryRunWorkerInstanceID,
				},
				StartedAt: &now,
			},
		}
		if buildStatus == common.StagingTaskStatusSucceeded {
			si.Build.Phase = common.StagingPhaseCompleted
			si.Build.Progress.Phase = common.StagingPhaseCompleted
			si.Build.Progress.Percent = 100
			si.Build.CompletedAt = &now
		}
		out = append(out, si)
	}
	return out
}

func modelAssetIDs(models []plan.Model) []string {
	ids := make([]string, 0, len(models))
	for _, m := range models {
		ids = append(ids, m.ID)
	}
	return ids
}

func assetNamesFromModels(models []plan.Model) map[string]string {
	return assetNameMap(len(models), func(i int) (id, name string) {
		return models[i].ID, models[i].Name
	})
}

func assetNamesFromImages(images []plan.Image) map[string]string {
	return assetNameMap(len(images), func(i int) (id, name string) {
		return images[i].ID, images[i].Name
	})
}

func assetNameMap(n int, at func(i int) (id, name string)) map[string]string {
	names := make(map[string]string, n)
	for i := 0; i < n; i++ {
		id, name := at(i)
		if name == "" {
			name = id
		}
		names[id] = name
	}
	return names
}
