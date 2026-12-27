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

	"lvx-deploy/internal/deploy/inflight"
	"lvx-deploy/internal/types/plan"
)

// ReconcileInFlight refreshes staging/build state from AWS before the CLI decides
// apply vs resume. It never launches new staging or image-build workers.
func ReconcileInFlight(ctx context.Context, o *Orchestrator) error {
	if o == nil {
		return nil
	}
	if err := o.reconcileStaging(ctx); err != nil {
		return fmt.Errorf("failed to reconcile staging state: %w", err)
	}

	report := inflight.DetectInFlight(o.Project)
	if !report.Any() {
		return o.saveProjects()
	}

	provider, bucket, dockerHubSecret, ok := o.stagingProviderContext()
	if !ok {
		return o.saveProjects()
	}

	stagingSubnetID, err := o.stagingSubnetID()
	if err != nil {
		return err
	}

	if len(report.ImageBuilds) > 0 {
		images := collectPlanImagesByID(o.Project.Assets.Images, report.ImageBuilds)
		if len(images) > 0 {
			builds, err := requireCapability[ImageBuildProvider](provider, "image builds")
			if err != nil {
				return err
			}
			pollOpts := &ImageBuildOptions{LaunchWorkers: false}
			updated, _, err := builds.EnsureImageBuilds(
				ctx, bucket, stagingSubnetID, dockerHubSecret, images, o.StateProject.Images, o.StateProject.Models,
				o.existingImageBuildWorkerInfra(), pollOpts,
			)
			if err != nil {
				return fmt.Errorf("failed to poll image builds: %w", err)
			}
			if updated != nil {
				o.StateProject.Images = updated
				o.refreshAssetViews()
			}
		}
	}

	if report.ModelStagingWorkers || len(report.ModelStaging) > 0 {
		models := collectModelsInFlightForPoll(o, report)
		if len(models) > 0 {
			staging, err := requireCapability[ModelStagingProvider](provider, "model staging")
			if err != nil {
				return err
			}
			pollOpts := &StagingQueueOptions{LaunchWorker: false}
			q, _, err := staging.EnsureModelStagingQueue(
				ctx, bucket, stagingSubnetID, models, o.StateProject.Models, o.existingModelWorkerInfra(), pollOpts,
			)
			if err != nil {
				return fmt.Errorf("failed to poll model staging queue: %w", err)
			}
			if q != nil {
				o.storeModelStagingQueue(q)
			}
		}
	}

	return o.saveProjects()
}

func collectPlanImagesByID(images []plan.Image, items []inflight.Item) []plan.Image {
	want := make(map[string]struct{}, len(items))
	for _, item := range items {
		if item.ID != "" {
			want[item.ID] = struct{}{}
		}
	}
	var out []plan.Image
	for _, img := range images {
		if _, ok := want[img.ID]; ok {
			out = append(out, img)
		}
	}
	return out
}

func collectModelsInFlightForPoll(o *Orchestrator, report inflight.Report) []plan.Model {
	want := make(map[string]struct{}, len(report.ModelStaging))
	for _, item := range report.ModelStaging {
		if item.ID != "" {
			want[item.ID] = struct{}{}
		}
	}
	var out []plan.Model
	for _, m := range o.Project.Assets.Models {
		if _, ok := want[m.ID]; ok {
			out = append(out, m)
		}
	}
	if len(out) == 0 && report.ModelStagingWorkers {
		return collectStagingModels(
			o.Project.Assets.Models,
			o.StateProject.Models,
			o.Project.Assets.Images,
			o.Project.Assets.StateImages,
		)
	}
	return out
}
