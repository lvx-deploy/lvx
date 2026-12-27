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

package inflight

import (
	"lvx-deploy/internal/types"
	"lvx-deploy/internal/types/common"
	"lvx-deploy/internal/types/plan"
	"lvx-deploy/internal/types/state"
)

// Kind classifies in-flight deploy work for messaging and session classification.
type Kind string

const (
	KindImageBuild       Kind = "image_build"
	KindModelStaging     Kind = "model_staging"
	KindServiceBootstrap Kind = "service_bootstrap"
	KindServiceDelete    Kind = "service_delete"
)

// Item is one component with ongoing deploy work.
type Item struct {
	Kind Kind
	ID   string
	Name string // plan display name when available
	// HasWorker is true when an image build has a live EC2 worker in state.
	HasWorker bool
}

// Report summarizes deploy work still in progress according to merged state.
type Report struct {
	ImageBuilds           []Item
	ModelStaging          []Item
	ServicesBootstrapping []Item
	ServicesDeleting      []Item
	// ModelStagingWorkers is true when the project model-staging queue or worker
	// is active but no model ID could be attributed (e.g. worker between tasks).
	ModelStagingWorkers bool
}

// Any reports whether any in-flight work was detected.
func (r Report) Any() bool {
	if r.ModelStagingWorkers {
		return true
	}
	return len(r.ImageBuilds) > 0 || len(r.ModelStaging) > 0 || len(r.ServicesBootstrapping) > 0 || len(r.ServicesDeleting) > 0
}

// DetectInFlight inspects merged runtime project state for ongoing image builds,
// model staging, service bootstrap (DEPLOYING), and service deletion.
func DetectInFlight(project *types.Project) Report {
	if project == nil {
		return Report{}
	}
	var report Report
	report.ImageBuilds = detectImageBuilds(project)
	report.ModelStaging, report.ModelStagingWorkers = detectModelStaging(project)
	report.ServicesBootstrapping = detectServicesBootstrapping(project)
	report.ServicesDeleting = detectServicesDeleting(project)
	return report
}

func detectImageBuilds(project *types.Project) []Item {
	var items []Item
	for _, si := range project.Assets.StateImages {
		if !state.ImageBuildActive(si) {
			continue
		}
		items = append(items, Item{
			Kind:      KindImageBuild,
			ID:        si.ID,
			Name:      planAssetName(project.Assets.Images, si.ID),
			HasWorker: state.ImageBuildHasWorker(si),
		})
	}
	return items
}

func detectModelStaging(project *types.Project) ([]Item, bool) {
	seen := make(map[string]struct{})
	var items []Item

	addModel := func(id string) {
		if id == "" {
			return
		}
		if _, ok := seen[id]; ok {
			return
		}
		seen[id] = struct{}{}
		items = append(items, Item{
			Kind: KindModelStaging,
			ID:   id,
			Name: planModelName(project.Assets.Models, id),
		})
	}

	for _, sm := range project.Assets.StateModels {
		if modelStagingInFlight(sm) {
			addModel(sm.ID)
		}
	}

	queue := modelStagingQueue(project)
	for _, task := range queue.Tasks {
		switch task.Status {
		case common.StagingTaskStatusQueued, common.StagingTaskStatusRunning:
			addModel(task.ModelID)
		default:
		}
	}

	workers := modelStagingWorkers(project)
	workersActive := workers.HasActiveStagingWorkers()
	orphanWorker := workersActive && len(items) == 0
	return items, orphanWorker
}

func modelStagingWorkers(project *types.Project) state.StagingWorkers {
	if project == nil || project.StateProvider.AWS == nil {
		return state.StagingWorkers{}
	}
	return project.StateProvider.AWS.TempEC2Workers
}

func modelStagingQueue(project *types.Project) common.StagingQueue {
	return modelStagingWorkers(project).ModelStaging
}

// ModelStagingInFlight reports whether model state indicates ongoing staging work.
// STAGING status alone is a deploy seed placeholder (e.g. integrated image build) and
// is not treated as in-flight unless a staging task is queued or running.
func ModelStagingInFlight(sm state.Model) bool {
	switch sm.Staging.Status {
	case common.StagingTaskStatusQueued, common.StagingTaskStatusRunning:
		return true
	default:
		return false
	}
}

func modelStagingInFlight(sm state.Model) bool {
	return ModelStagingInFlight(sm)
}

func detectServicesBootstrapping(project *types.Project) []Item {
	var items []Item
	for _, srv := range project.Services {
		if srv.State.Status != state.ServiceStatusDeploying {
			continue
		}
		items = append(items, Item{
			Kind: KindServiceBootstrap,
			ID:   srv.ID,
			Name: srv.DisplayName(),
		})
	}
	return items
}

func detectServicesDeleting(project *types.Project) []Item {
	var items []Item
	for _, srv := range project.Services {
		if !serviceDeleteInFlight(srv) {
			continue
		}
		items = append(items, Item{
			Kind: KindServiceDelete,
			ID:   srv.ID,
			Name: srv.DisplayName(),
		})
	}
	return items
}

func serviceDeleteInFlight(service types.Service) bool {
	if service.State.Status == state.ServiceStatusDeleting {
		return true
	}
	journal := service.State.DeployJournal
	return journal != nil && journal.Operation == state.OperationDelete && journal.Status == state.StatusRunning
}

func planAssetName(images []plan.Image, id string) string {
	for _, img := range images {
		if img.ID == id {
			return img.Name
		}
	}
	return ""
}

func planModelName(models []plan.Model, id string) string {
	for _, m := range models {
		if m.ID == id {
			return m.Name
		}
	}
	return ""
}
