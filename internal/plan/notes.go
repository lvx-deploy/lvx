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

package plan

import (
	"fmt"
	"strings"

	"lvx-deploy/internal/clioutput"
	"lvx-deploy/internal/runtimecache"
	"lvx-deploy/internal/types"
	"lvx-deploy/internal/types/common"
	"lvx-deploy/internal/types/plan"
	"lvx-deploy/internal/types/state"
)

// generateNotes analyzes the plan and generates contextual notes.
// Runtime/instance compatibility notes were removed when compatibility
// enforcement was dropped from the service workflow.
func (f *Formatter) generateNotes() []string {
	var notes []string

	if f.diff != nil {
		credentials := f.diff.Credentials.DockerHubSecret
		if len(f.diff.Images.ToBuild) > 0 || credentials == common.ActionCreate || credentials == common.ActionUpdate {
			notes = append(notes, fmt.Sprintf("ECR expires cached runtime images %d days after push. Older images may expire soon after the policy first applies.", runtimecache.CacheRetentionDays))
		}
	}

	for _, note := range f.planDiffPartialCoverageNotes() {
		notes = append(notes, note)
	}

	if f.diff != nil && f.diff.Models.RunningWorker != nil {
		notes = append(notes, f.runningWorkerNotice(f.diff.Models.RunningWorker, "Model"))
	}

	if f.hasStagingInProgress() {
		notes = append(notes, "One or more assets have in-progress staging\nThis plan was calculated from last-synced state and may not reflect the latest staging progress\nRun `lvx staging` to sync staging state before deploying")
	}

	for _, note := range f.stagingFailureNotes() {
		notes = append(notes, note)
	}

	for _, note := range f.imageBuildBlockedNotes() {
		notes = append(notes, note)
	}

	for _, note := range f.serviceImageBlockedNotes() {
		notes = append(notes, note)
	}

	for _, note := range f.immutableImageReleaseNotes() {
		notes = append(notes, note)
	}

	if note := f.servicesWithoutEndpointsNote(); note != "" {
		notes = append(notes, note)
	}

	for _, note := range f.endpointAuthNotes() {
		notes = append(notes, note)
	}

	if note := f.projectDeleteNote(); note != "" {
		notes = append(notes, note)
	}

	notes = append(notes, f.reconcileInfos...)
	return notes
}

const projectDeletePlanNote = "Project is planned for deletion - see Order of Operations for teardown steps. Run `lvx project restore` to undo."

func (f *Formatter) projectDeleteNote() string {
	if f.diff == nil || !f.diff.Project.DeletePending {
		return ""
	}
	return projectDeletePlanNote
}

// servicesWithoutEndpointsNote warns that services no longer expose a public URL
// without an endpoint component.
func (f *Formatter) servicesWithoutEndpointsNote() string {
	if f.diff == nil || f.diff.Plan == nil {
		return ""
	}
	if len(f.diff.Plan.Services) == 0 {
		return ""
	}
	if len(f.diff.Plan.Endpoints) > 0 {
		return ""
	}
	return "Services do not create public ALB routes. LVX Deploy uses a temporary internal route for health checks. Add an endpoint to expose a service URL."
}

// endpointAuthNotes warns about endpoint auth policy vs linked keys.
func (f *Formatter) endpointAuthNotes() []string {
	if f.diff == nil || f.diff.Plan == nil {
		return nil
	}

	var notes []string
	for _, ept := range f.diff.Plan.Endpoints {
		if ept.OnDeploy == common.ActionDelete {
			continue
		}
		label := ept.DisplayName()
		if ept.Plan.Name != "" && ept.Plan.Name != ept.ID {
			label = fmt.Sprintf("%s (%s)", ept.Plan.Name, ept.ID)
		}
		hasKeys := endpointHasActiveKeys(f.diff.Plan.Keys, ept.ID)
		if ept.RequiresAuth() && !hasKeys {
			notes = append(notes, fmt.Sprintf(
				"Endpoint %s requires API key authentication but has no keys - add one with `lvx key add %s`",
				label, ept.DisplayName(),
			))
			continue
		}
		if !ept.RequiresAuth() && hasKeys {
			notes = append(notes, fmt.Sprintf(
				"Endpoint %s is public; linked keys will not be enforced",
				label,
			))
		}
	}
	return notes
}

func endpointHasActiveKeys(keys []types.Key, endpointID string) bool {
	for _, k := range keys {
		if k.OnDeploy == common.ActionDelete {
			continue
		}
		if k.Plan.EndpointID == endpointID {
			return true
		}
	}
	return false
}

func (f *Formatter) imageBuildBlockedNotes() []string {
	planModels := planModelMap(f.diff.Plan.Assets.Models)
	stateModels := stateModelMap(f.diff.State.Assets.StateModels)

	var notes []string
	for _, img := range f.diff.Images.ToBuild {
		pending := imagePendingDeps(img, planModels, stateModels)
		if len(pending) == 0 {
			continue
		}
		notes = append(notes, imageBlockedNote(img, pending))
	}
	return notes
}

// stagingFailureNotes returns plan notes for models and images whose staging/build failed.
func (f *Formatter) stagingFailureNotes() []string {
	var notes []string
	stateModels := map[string]state.Model{}
	for _, m := range f.diff.State.Assets.StateModels {
		stateModels[m.ID] = m
	}
	for _, pm := range f.diff.Models.ToStage {
		sm, ok := stateModels[pm.ID]
		if !ok || sm.Status != state.ModelStatusError {
			continue
		}
		msg := stagingFailureMessage(sm.Staging.Error)
		name := pm.Name
		if name == "" {
			name = pm.ID
		}
		note := fmt.Sprintf("Model %s (%s) staging previously failed", name, pm.ID)
		if msg != "" {
			note += ": " + msg
		}
		note += "\nDeploy will retry from scratch"
		notes = append(notes, note)
	}

	stateImages := map[string]state.Image{}
	for _, img := range f.diff.State.Assets.StateImages {
		stateImages[img.ID] = img
	}
	var retries []string
	for _, pi := range f.diff.Images.ToBuild {
		si, ok := stateImages[pi.ID]
		if !ok || si.Status != state.ImageStatusError {
			continue
		}
		label := pi.ID
		if pi.Name != "" && pi.Name != pi.ID {
			label = fmt.Sprintf("%s (%s)", pi.Name, pi.ID)
		}
		retries = append(retries, fmt.Sprintf("%s - %s", label, common.ImageBuildFailureSummary(si.Build.Error)))
	}
	if len(retries) > 0 {
		title := fmt.Sprintf("Deploy will retry %d failed image builds:", len(retries))
		if len(retries) == 1 {
			title = "Deploy will retry 1 failed image build:"
		}
		retries = append(retries, "", "Run `lvx staging` for failure details and CloudWatch logs.")
		notes = append(notes, clioutput.DetailLines(title, retries...))
	}

	return notes
}

// serviceImageBlockedNotes returns notes for services whose linked image is not
// yet READY (or BUILDING). Covers both CREATE and UPDATE service ops.
func (f *Formatter) serviceImageBlockedNotes() []string {
	if f.diff == nil || f.diff.State == nil {
		return nil
	}

	stateImages := map[string]state.Image{}
	for _, img := range f.diff.State.Assets.StateImages {
		stateImages[img.ID] = img
	}
	planImages := map[string]plan.Image{}
	if f.diff.Plan != nil {
		for _, img := range f.diff.Plan.Assets.Images {
			planImages[img.ID] = img
		}
	}

	var notes []string
	services := append(append([]types.Service{}, f.diff.Services.ToCreate...), f.diff.Services.ToUpdate...)
	for _, srv := range services {
		if srv.Plan.ImageID == "" {
			continue
		}
		si, ok := stateImages[srv.Plan.ImageID]
		if ok && (si.Status == state.ImageStatusReady || si.Status == state.ImageStatusBuilding) {
			continue
		}
		imageLabel := srv.Plan.ImageID
		if pi, found := planImages[srv.Plan.ImageID]; found {
			if pi.Name != "" {
				imageLabel = fmt.Sprintf("%s (%s)", pi.Name, pi.ID)
			}
		}
		notes = append(notes, fmt.Sprintf("Service %s is blocked until image %s is READY", srv.Label(), imageLabel))
	}
	return notes
}

// immutableImageReleaseNotes tells users that rebuilding an image does not roll
// existing ACTIVE services onto the new launch image (immutable release model).
func (f *Formatter) immutableImageReleaseNotes() []string {
	if f.diff == nil || f.diff.Plan == nil || f.diff.State == nil {
		return nil
	}

	stateByID := map[string]types.Service{}
	for _, srv := range f.diff.State.Services {
		stateByID[srv.ID] = srv
	}

	rebuildIDs := map[string]plan.Image{}
	for _, img := range f.diff.Images.ToBuild {
		rebuildIDs[img.ID] = img
	}
	for _, img := range f.diff.Images.Stale {
		rebuildIDs[img.ID] = img
	}
	if len(rebuildIDs) == 0 {
		return nil
	}

	var notes []string
	seen := map[string]struct{}{}
	for _, srv := range f.diff.Plan.Services {
		imageID := srv.Plan.ImageID
		if imageID == "" {
			continue
		}
		img, rebuilding := rebuildIDs[imageID]
		if !rebuilding {
			continue
		}
		stateSrv, ok := stateByID[srv.ID]
		if !ok || stateSrv.State.Status != state.ServiceStatusActive {
			continue
		}
		if _, dup := seen[imageID]; dup {
			continue
		}
		seen[imageID] = struct{}{}

		name := img.Name
		if name == "" {
			for _, pi := range f.diff.Plan.Assets.Images {
				if pi.ID == imageID {
					name = pi.Name
					break
				}
			}
		}
		if name == "" {
			name = imageID
		}
		notes = append(notes, fmt.Sprintf(
			"Image %s (%s) will rebuild. Existing services using this image keep their current launch image - add a new service, then `lvx endpoint edit <endpoint> --service <new service>` and deploy to adopt the new build.",
			name, imageID,
		))
	}
	return notes
}

func stagingFailureMessage(err *common.StagingError) string {
	if err == nil || err.Message == "" {
		return ""
	}
	line := strings.Split(strings.TrimSpace(err.Message), "\n")[0]
	if len(line) > 120 {
		return line[:117] + "..."
	}
	return line
}

// hasStagingInProgress returns true when any model in state is currently staging.
func (f *Formatter) hasStagingInProgress() bool {
	for _, m := range f.diff.State.Assets.StateModels {
		if m.Status == state.ModelStatusStaging {
			return true
		}
	}
	return false
}
