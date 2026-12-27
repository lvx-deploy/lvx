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
	"reflect"
	"testing"
	"time"

	"lvx-deploy/internal/types/common"
	"lvx-deploy/internal/types/plan"
	"lvx-deploy/internal/types/state"
)

func TestObservedAssetsAreIsolatedFromInputAndMergedView(t *testing.T) {
	now := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	exitCode := 1
	input := state.Project{ID: "prj-test1234",
		Models: []state.Model{{Component: state.Component{ID: "mdl-only", Meta: common.ComponentMeta{UpdatedAt: &now}},
			Source:  common.ModelSource{HuggingFace: &common.ModelSourceHuggingFace{SafetensorsParametersByDtype: map[string]int64{"F16": 1}}},
			Staging: state.ModelStaging{Progress: common.StagingProgress{Checklist: []common.ImageBuildStepProgress{{Message: "before"}}}},
			AWS:     &state.ModelAWS{DeployJournal: &state.AWSDeployJournal{Steps: map[string]state.Step{"step": {Ops: []state.StepOp{{Label: "before"}}}}}},
		}},
		Images: []state.Image{{Component: state.ComponentID("img-only"),
			Build: state.ImageBuild{Destination: state.ImageDestination{RootSnapshotIDs: []string{"snap-before"}},
				Worker: &common.StagingWorkerSnapshot{Error: &common.StagingError{Diagnostics: []string{"before"}, Container: &common.StagingContainerFailure{ExitCode: &exitCode}}}},
		}},
	}
	o, err := NewOrchestrator(&plan.Project{ID: input.ID}, &input)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(input.Models, o.StateProject.Models) || !reflect.DeepEqual(input.Images, o.StateProject.Images) {
		t.Fatal("asset copy changed values")
	}
	input.Models[0].Source.HuggingFace.SafetensorsParametersByDtype["F16"] = 2
	input.Models[0].AWS.DeployJournal.Steps["step"].Ops[0].Label = "input"
	input.Images[0].Build.Destination.RootSnapshotIDs[0] = "snap-input"
	input.Images[0].Build.Worker.Error.Diagnostics[0] = "input"
	*input.Images[0].Build.Worker.Error.Container.ExitCode = 2
	model := &o.StateProject.Models[0]
	image := &o.StateProject.Images[0]
	if model.Source.HuggingFace.SafetensorsParametersByDtype["F16"] != 1 || model.AWS.DeployJournal.Steps["step"].Ops[0].Label != "before" || image.Build.Destination.RootSnapshotIDs[0] != "snap-before" || image.Build.Worker.Error.Diagnostics[0] != "before" || *image.Build.Worker.Error.Container.ExitCode != 1 {
		t.Fatal("input aliases observed assets")
	}
	o.Project.Assets.StateModels[0].Staging.Progress.Checklist[0].Message = "view"
	o.Project.Assets.StateImages[0].Build.Worker.Error.Diagnostics[0] = "view"
	if model.Staging.Progress.Checklist[0].Message != "before" || image.Build.Worker.Error.Diagnostics[0] != "before" {
		t.Fatal("merged view aliases observed assets")
	}
	o.refreshAssetViews()
	o.Project.Assets.StateImages[0].Build.Destination.RootSnapshotIDs[0] = "snap-view"
	if image.Build.Destination.RootSnapshotIDs[0] != "snap-before" {
		t.Fatal("refreshed merged view aliases observed assets")
	}
	model.Source.HuggingFace.SafetensorsParametersByDtype["F16"] = 3
	providerView := o.Project
	o.Project.ModelStagingWorkerType = "c7i.4xlarge"
	o.Project.ModelStagingWorkerVCPUs = 16
	if err := o.RefreshMergedProject(plan.Project{ID: input.ID}); err != nil {
		t.Fatal(err)
	}
	if o.Project != providerView || o.Project.ModelStagingWorkerType != "c7i.4xlarge" || o.Project.ModelStagingWorkerVCPUs != 16 || o.Project.Assets.StateModels[0].Source.HuggingFace.SafetensorsParametersByDtype["F16"] != 3 {
		t.Fatal("merged refresh lost the provider reference or current observed state")
	}
	o.Project.Assets.StateModels[0].Source.HuggingFace.SafetensorsParametersByDtype["F16"] = 4
	if model.Source.HuggingFace.SafetensorsParametersByDtype["F16"] != 3 {
		t.Fatal("rebuilt merged view aliases observed assets")
	}
}
