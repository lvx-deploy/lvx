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

package ec2quota

import (
	"strings"

	"lvx-deploy/internal/planner"
	"lvx-deploy/internal/servicescaling"
	"lvx-deploy/internal/types"
	plantypes "lvx-deploy/internal/types/plan"
	"lvx-deploy/internal/types/state"
)

// HasLaunchCapacityWork reports whether the execution plan will launch EC2 instances
// that count toward On-Demand vCPU quotas.
func HasLaunchCapacityWork(exec *planner.ExecutionPlan) bool {
	if exec == nil || exec.Diff == nil {
		return false
	}
	diff := exec.Diff
	if len(diff.Images.ToBuild) > 0 {
		return true
	}
	if diff.Models.NeedsWorkerCreate {
		return true
	}
	if len(diff.Services.ToCreate) > 0 {
		return true
	}
	for _, svc := range diff.Services.ToUpdate {
		if serviceUpdateAddsCapacity(svc) {
			return true
		}
	}
	return false
}

// DemandFromExecutionPlan builds quota demand input from a deploy execution plan.
func DemandFromExecutionPlan(exec *planner.ExecutionPlan, project *types.Project, region string) (DemandInput, bool) {
	if !HasLaunchCapacityWork(exec) {
		return DemandInput{}, false
	}
	diff := exec.Diff
	planImages := map[string]plantypes.Image{}
	for _, img := range project.Assets.Images {
		if id := strings.TrimSpace(img.ID); id != "" {
			planImages[id] = img
		}
	}
	stateImages := map[string]state.Image{}
	for _, img := range project.Assets.StateImages {
		if id := strings.TrimSpace(img.ID); id != "" {
			stateImages[id] = img
		}
	}
	var servicesToUpdate []types.Service
	for _, svc := range diff.Services.ToUpdate {
		if serviceUpdateAddsCapacity(svc) {
			servicesToUpdate = append(servicesToUpdate, svc)
		}
	}
	return DemandInput{
		Region:           strings.TrimSpace(region),
		ImagesToBuild:    diff.Images.ToBuild,
		StateImagesByID:  stateImages,
		PlanImagesByID:   planImages,
		ModelStaging:     ModelStagingInput{NeedsWorkerCreate: diff.Models.NeedsWorkerCreate, InstanceType: project.ModelStagingWorkerType, VCPUs: project.ModelStagingWorkerVCPUs, RunningWorker: diff.Models.RunningWorker},
		ServicesToCreate: diff.Services.ToCreate,
		ServicesToUpdate: servicesToUpdate,
	}, true
}

func serviceUpdateAddsCapacity(svc types.Service) bool {
	norm := servicescaling.Norm(svc.Plan.Scaling)
	if norm.Max == 0 {
		return false
	}
	oldMax := 0
	if svc.State.ReconciledScaling != nil {
		oldMax = svc.State.ReconciledScaling.MaxInstances
	}
	return int(norm.Max) > oldMax
}
