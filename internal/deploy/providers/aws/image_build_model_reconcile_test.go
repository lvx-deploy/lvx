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
	"testing"

	"lvx-deploy/internal/types/common"
	"lvx-deploy/internal/types/state"
)

func TestReconcileIntegratedModelPlaceholders_FailedImageBuild(t *testing.T) {
	stateProj := &state.Project{
		Models: []state.Model{{
			Component: state.ComponentID("mdl-1"),
			Status:    state.ModelStatusStaging,
		}},
		Images: []state.Image{{
			Component: state.ComponentID("img-1"),
			ModelID:   "mdl-1",
			Status:    state.ImageStatusError,
			Build: state.ImageBuild{
				Status: common.StagingTaskStatusFailed,
				Error:  &common.StagingError{Message: "launch failed", Retryable: true},
			},
		}},
	}
	reconcileIntegratedModelPlaceholders(stateProj)
	if stateProj.Models[0].Status != state.ModelStatusError {
		t.Fatalf("model status = %q, want ERROR", stateProj.Models[0].Status)
	}
	if stateProj.Models[0].Staging.Error == nil || stateProj.Models[0].Staging.Error.Message != "launch failed" {
		t.Fatalf("model staging error = %+v", stateProj.Models[0].Staging.Error)
	}
}

func TestReconcileIntegratedModelPlaceholders_ActiveModelStagingUntouched(t *testing.T) {
	stateProj := &state.Project{
		Models: []state.Model{{
			Component: state.ComponentID("mdl-1"),
			Status:    state.ModelStatusStaging,
			Staging: state.ModelStaging{
				Status: common.StagingTaskStatusRunning,
			},
		}},
		Images: []state.Image{{
			Component: state.ComponentID("img-1"),
			ModelID:   "mdl-1",
			Status:    state.ImageStatusError,
		}},
	}
	reconcileIntegratedModelPlaceholders(stateProj)
	if stateProj.Models[0].Status != state.ModelStatusStaging {
		t.Fatalf("model status = %q, want STAGING", stateProj.Models[0].Status)
	}
}
