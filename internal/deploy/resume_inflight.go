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
	"context"
	"fmt"
	"lvx-deploy/internal/deploy/deployment"

	"lvx-deploy/internal/deploy/inflight"
	"lvx-deploy/internal/types/plan"
	"lvx-deploy/internal/types/state"
)

// finishResumeInFlight runs watch-only phases for in-flight work not covered by the
// current execution plan (for example after detach when on_deploy was cleared).
func (o *Orchestrator) finishResumeInFlight(ctx context.Context) error {
	if !o.ResumeMode {
		return nil
	}

	report := inflight.DetectInFlight(o.Project)
	if !report.Any() {
		return nil
	}

	ep := o.ExecutionPlan

	if len(report.ImageBuilds) > 0 && (ep == nil || !ep.NeedsImageBuild()) {
		result, err := o.deployImageBuildWatch(ctx)
		if err != nil {
			return err
		}
		if err := o.persistImageBuildWatchResult(result); err != nil {
			return err
		}
	}

	if (report.ModelStagingWorkers || len(report.ModelStaging) > 0) && (ep == nil || !ep.NeedsModelStaging()) {
		if err := o.deployModelStaging(ctx); err != nil {
			return err
		}
		if err := o.saveProjects(); err != nil {
			return fmt.Errorf("failed to persist model staging state: %w", err)
		}
	}

	if len(report.ServicesBootstrapping) > 0 && (ep == nil || !ep.HasServiceDeployWork()) {
		if err := o.runServiceBootstrapPhase(ctx); err != nil {
			return err
		}
		if err := o.saveProjects(); err != nil {
			return fmt.Errorf("failed to persist service bootstrap state: %w", err)
		}
	}

	return nil
}

func (o *Orchestrator) shouldSkipImageBuildWorkerPhase() bool {
	if !o.ResumeMode {
		return false
	}
	images := collectImagesForBuildWatch(o)
	if len(images) == 0 {
		return true
	}
	stateMap := deployment.IndexStateImages(o.StateProject.Images)
	for _, img := range images {
		si, ok := stateMap[img.ID]
		if !ok || !state.ImageBuildActive(si) {
			return false
		}
	}
	return true
}

func (o *Orchestrator) shouldSkipModelStagingWorkerPhase() bool {
	if !o.ResumeMode {
		return false
	}
	if o.StateProject.Provider.AWS == nil {
		return false
	}
	return o.StateProject.Provider.AWS.TempEC2Workers.HasActiveStagingWorkers()
}

func (o *Orchestrator) imageBuildWorkerLaunchEnabled() bool {
	if !o.ResumeMode {
		return true
	}
	return !state.HasActiveImageBuildWorkers(o.StateProject.Images)
}

func (o *Orchestrator) modelStagingWorkerLaunchEnabled() bool {
	if !o.ResumeMode {
		return true
	}
	if o.StateProject.Provider.AWS == nil {
		return true
	}
	return !o.StateProject.Provider.AWS.TempEC2Workers.HasActiveStagingWorkers()
}

func collectImagesForBuildWatch(o *Orchestrator) []plan.Image {
	if o == nil {
		return nil
	}
	images := collectImagesToBuild(o.Project.Assets.Images, o.StateProject.Images, o.StateProject.Models)
	if len(images) > 0 || !o.ResumeMode {
		return images
	}
	report := inflight.DetectInFlight(o.Project)
	return collectPlanImagesByID(o.Project.Assets.Images, report.ImageBuilds)
}

func collectModelsForStagingWatch(o *Orchestrator) []plan.Model {
	if o == nil {
		return nil
	}
	models := collectStagingModels(
		o.Project.Assets.Models,
		o.StateProject.Models,
		o.Project.Assets.Images,
		o.Project.Assets.StateImages,
	)
	if len(models) > 0 || !o.ResumeMode {
		return models
	}
	return collectPlanModelsInFlight(o.Project.Assets.Models, o.StateProject.Models)
}

func collectPlanModelsInFlight(planModels []plan.Model, stateModels []state.Model) []plan.Model {
	planByID := make(map[string]plan.Model, len(planModels))
	for _, m := range planModels {
		planByID[m.ID] = m
	}
	var out []plan.Model
	for _, sm := range stateModels {
		if !inflight.ModelStagingInFlight(sm) {
			continue
		}
		if pm, ok := planByID[sm.ID]; ok {
			out = append(out, pm)
			continue
		}
		out = append(out, plan.Model{Component: plan.Component{ID: sm.ID}})
	}
	return out
}
