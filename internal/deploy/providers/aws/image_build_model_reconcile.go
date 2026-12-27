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
	"fmt"
	"lvx-deploy/internal/deploy/providers/aws/workers/modelstaging"
	"lvx-deploy/internal/deploy/providers/aws/workers/shared"
	"time"

	"lvx-deploy/internal/types/common"
	"lvx-deploy/internal/types/state"
)

func (p *Provider) reconcileModelFromImageBuild(
	ctx context.Context,
	s3Client shared.S3API,
	bucket string,
	stateProj *state.Project,
	task *common.StagingTask,
	now time.Time,
) error {
	if stateProj == nil || task == nil || task.Destination.AMI == nil {
		return nil
	}
	dest := task.Destination.AMI
	if dest.ModelAcquisition != common.ImageModelAcquisitionHuggingFace {
		return nil
	}

	modelID := task.ModelID
	if modelID == "" {
		modelID = dest.StagingModelID
	}
	if modelID == "" {
		return nil
	}

	present, err := modelManifestPresent(ctx, s3Client, bucket, modelID)
	if err != nil {
		return fmt.Errorf("reconcile: failed to check model manifest for %s: %w", modelID, err)
	}
	if !present {
		return nil
	}

	sm := findStateModelByID(stateProj, modelID)
	if sm == nil {
		src := common.ModelSource{}
		if dest.ModelSource != nil {
			src = *dest.ModelSource
		}
		stateProj.Models = append(stateProj.Models, state.Model{
			Component: state.Component{ID: modelID},
			Status:    state.ModelStatusStaging,
			Source:    src,
		})
		sm = &stateProj.Models[len(stateProj.Models)-1]
	}

	if sm.Status == state.ModelStatusReady {
		return nil
	}

	applyModelReadyState(sm, nil, bucket, nil, now)
	if dest.ModelSource != nil {
		sm.Source = *dest.ModelSource
	}
	sm.Staging.Destination = modelstaging.BuildModelS3Destination(bucket, modelID)
	sm.Staging.UpdatedAt = &now
	return nil
}

func findStateModelByID(stateProj *state.Project, modelID string) *state.Model {
	for i := range stateProj.Models {
		if stateProj.Models[i].ID == modelID {
			return &stateProj.Models[i]
		}
	}
	return nil
}

// reconcileIntegratedModelPlaceholders aligns model placeholders seeded for integrated
// image builds with terminal image build state (no separate model staging worker).
func reconcileIntegratedModelPlaceholders(stateProj *state.Project) {
	if stateProj == nil {
		return
	}
	for i := range stateProj.Models {
		m := &stateProj.Models[i]
		if !integratedModelPlaceholder(*m) {
			continue
		}
		si, ok := stateImageForModelID(stateProj.Images, m.ID)
		if !ok {
			continue
		}
		switch si.Status {
		case state.ImageStatusError:
			m.Status = state.ModelStatusError
			if si.Build.Error != nil {
				errCopy := *si.Build.Error
				m.Staging.Error = &errCopy
			}
		case state.ImageStatusReady:
			if m.Status != state.ModelStatusReady {
				m.Status = state.ModelStatusReady
				m.Staging.Error = nil
			}
		default:
		}
	}
}

func integratedModelPlaceholder(m state.Model) bool {
	if m.Status != state.ModelStatusStaging {
		return false
	}
	switch m.Staging.Status {
	case common.StagingTaskStatusQueued, common.StagingTaskStatusRunning:
		return false
	default:
		return true
	}
}

func stateImageForModelID(images []state.Image, modelID string) (state.Image, bool) {
	for _, si := range images {
		if si.ModelID == modelID {
			return si, true
		}
	}
	return state.Image{}, false
}
