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
	"errors"
	"slices"
	"strings"
	"testing"

	"lvx-deploy/internal/deploy/render"
	"lvx-deploy/internal/inferencepolicy"
	"lvx-deploy/internal/planner"
	"lvx-deploy/internal/types"
	"lvx-deploy/internal/types/common"
	"lvx-deploy/internal/types/plan"
	"lvx-deploy/internal/types/state"
)

func TestInferencePolicyGuard_ImageLifecycle(t *testing.T) {
	tests := []struct {
		name        string
		project     *types.Project
		state       *types.Project
		wantBlocked bool
		wantAction  inferencepolicy.Action
	}{
		{
			name:        "hand-edited create",
			project:     projectWithImages(unsupportedImage(common.ActionCreate)),
			state:       &types.Project{},
			wantBlocked: true,
			wantAction:  inferencepolicy.ActionCreate,
		},
		{
			name:    "state-driven retry",
			project: projectWithImages(unsupportedImage("")),
			state: projectWithImageState(state.Image{
				Component: state.ComponentID("img-unsupported"),
				Status:    state.ImageStatusError,
			}),
			wantBlocked: true,
			wantAction:  inferencepolicy.ActionRetry,
		},
		{
			name: "settled unsupported state with unrelated supported build",
			project: projectWithImages(
				unsupportedImage(""),
				supportedImage("img-supported", common.ActionCreate),
			),
			state: projectWithImageState(readyImageState("img-unsupported", "sha256:unsupported")),
		},
		{
			name:    "explicit unsupported delete",
			project: projectWithImages(unsupportedImage(common.ActionDelete)),
			state:   projectWithImageState(readyImageState("img-unsupported", "sha256:unsupported")),
		},
		{
			name: "project cascade delete",
			project: func() *types.Project {
				project := projectWithImages(unsupportedImage(common.ActionDelete))
				project.OnDeploy = common.ActionDelete
				return project
			}(),
			state: projectWithImageState(readyImageState("img-unsupported", "sha256:unsupported")),
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			execPlan, err := planner.BuildExecutionPlan(tt.project, tt.state, planner.ExecutionPlanOptions{Mode: planner.PlanModeLocal})
			if err != nil {
				t.Fatal(err)
			}
			violations := PendingInferencePolicyViolations(tt.project, execPlan)
			if got := len(violations) > 0; got != tt.wantBlocked {
				t.Fatalf("violations = %+v, blocked=%v", violations, got)
			}
			if tt.wantBlocked {
				if violations[0].Input.Action != tt.wantAction {
					t.Fatalf("action = %q, want %q", violations[0].Input.Action, tt.wantAction)
				}
				if violations[0].CleanupCommand() != "lvx image delete img-unsupported --cascade" {
					t.Fatalf("cleanup = %q", violations[0].CleanupCommand())
				}
			}
		})
	}
}

func TestInferenceSettingsGuardBlocksPendingBuildButAllowsCleanup(t *testing.T) {
	for _, action := range []common.Action{common.ActionCreate, common.ActionDelete} {
		image := supportedImage("img-context", action)
		image.Inference.RuntimeArgs = map[string]string{"max-model-len": "8192"}
		image.Resolved.Inference.RuntimeArgs = map[string]string{"max-model-len": "4096"}
		project := projectWithImages(image)
		baseline := &types.Project{}
		if action == common.ActionDelete {
			baseline = projectWithImageState(readyImageState(image.ID, image.Resolved.Fingerprint))
		}
		execPlan, err := planner.BuildExecutionPlan(project, baseline, planner.ExecutionPlanOptions{Mode: planner.PlanModeLocal})
		if err != nil {
			t.Fatal(err)
		}
		err = ValidateInferenceExecutionPlan(project, execPlan)
		if (err != nil) != (action == common.ActionCreate) {
			t.Fatalf("action %s: unexpected error %v", action, err)
		}
	}
}

func TestInferenceSettingsGuardChecksDerivedModeAndManagedArgs(t *testing.T) {
	for _, tag := range []string{"v0.34.0", "v0.36.0"} {
		t.Run(tag, func(t *testing.T) {
			image := supportedImage("img-qwen", common.ActionCreate)
			image.Resolved.Runtime.Tag = tag
			image.Resolved.Model.Source.HuggingFace = &common.ModelSourceHuggingFace{PipelineTag: "image-text-to-text", Config: &common.HFModelConfig{Architectures: []string{"Qwen3_5ForConditionalGeneration"}, ModelType: "qwen3_5", TextModelType: "qwen3_5_text", MaxModelLen: 8192}}
			project := projectWithImages(image)
			build := func() error {
				execPlan, err := planner.BuildExecutionPlan(project, &types.Project{}, planner.ExecutionPlanOptions{Mode: planner.PlanModeLocal})
				if err != nil {
					t.Fatal(err)
				}
				return ValidateInferenceExecutionPlan(project, execPlan)
			}
			if build() == nil {
				t.Fatal("must reject a missing derived text-only setting")
			}
			project.Assets.Images[0].Resolved.TextOnly = true
			project.Assets.Images[0].Resolved.ReasoningParser = "qwen3"
			if err := build(); err != nil {
				t.Fatalf("valid derived mode rejected: %v", err)
			}
			img := &project.Assets.Images[0]
			img.Inference.RuntimeArgs = common.RuntimeArgs{"max-model-len": "8193", "future-option": "opaque"}
			if build() == nil {
				t.Fatal("unpinned runtime arguments accepted")
			}
			img.Resolved.Inference = img.Inference
			if err := build(); err != nil {
				t.Fatalf("engine-owned settings rejected: %v", err)
			}
			img.Inference.RuntimeArgs["port"] = "9999"
			if build() == nil {
				t.Fatal("managed option must fail before provider work")
			}
		})
	}
}

func TestInferenceSettingsGuardRejectsEditedSnapshotBeforeServiceRollout(t *testing.T) {
	image := supportedImage("img-context", "")
	image.Resolved.ReasoningParser = "qwen3"
	project := projectWithImages(image)
	project.Services = []types.Service{{ID: "srv-context", OnDeploy: common.ActionCreate, Plan: types.ServiceConfig{ImageID: image.ID, InstanceType: "g5.xlarge"}}}
	baseline := projectWithImageState(readyImageState(image.ID, image.Resolved.Fingerprint))
	execPlan, err := planner.BuildExecutionPlan(project, baseline, planner.ExecutionPlanOptions{Mode: planner.PlanModeLocal})
	if err != nil {
		t.Fatal(err)
	}
	if err := ValidateInferenceExecutionPlan(project, execPlan); err == nil || !strings.Contains(err.Error(), "inconsistent inference settings") {
		t.Fatalf("edited reasoning settings must block a pending rollout: %v", err)
	}
}

func TestInferencePolicyGuard_BlocksServiceRolloutUsingUnsupportedImage(t *testing.T) {
	project := projectWithImages(unsupportedImage(""))
	project.Services = []types.Service{{
		ID:       "srv-unsupported",
		OnDeploy: common.ActionCreate,
		Plan: types.ServiceConfig{
			Name:         "unsupported-api",
			ImageID:      "img-unsupported",
			InstanceType: "g5.xlarge",
		},
	}}
	stateProject := projectWithImageState(readyImageState("img-unsupported", "sha256:unsupported"))
	execPlan, err := planner.BuildExecutionPlan(project, stateProject, planner.ExecutionPlanOptions{Mode: planner.PlanModeLocal})
	if err != nil {
		t.Fatal(err)
	}
	violations := PendingInferencePolicyViolations(project, execPlan)
	if len(violations) != 1 || violations[0].ComponentKind != common.ComponentKindService {
		t.Fatalf("violations = %+v", violations)
	}
	if violations[0].CleanupCommand() != "lvx service delete srv-unsupported --cascade" {
		t.Fatalf("cleanup = %q", violations[0].CleanupCommand())
	}
}

func TestInferencePolicyGuard_AggregatesIndependentServiceReasonBehindBlockedImage(t *testing.T) {
	image := unsupportedImage(common.ActionCreate)
	service := types.Service{
		ID:       "srv-multi",
		OnDeploy: common.ActionCreate,
		Plan: types.ServiceConfig{
			Name:               "multi-api",
			ImageID:            image.ID,
			InstanceType:       "g5.12xlarge",
			GPU:                &plan.ImageGPU{InstanceType: "g5.12xlarge", Count: 4, MemoryMiB: 22888},
			Architecture:       inferencepolicy.ArchitectureX8664,
			Accelerator:        inferencepolicy.AcceleratorNVIDIA,
			TensorParallelSize: 1,
		},
	}
	project := projectWithImages(image)
	project.Services = []types.Service{service}
	execPlan := &planner.ExecutionPlan{Diff: &planner.DiffResult{
		Images:   planner.ImageDiff{ToBuild: []plan.Image{image}},
		Services: planner.ServiceDiff{ToCreate: []types.Service{service}},
	}}

	violations := PendingInferencePolicyViolations(project, execPlan)
	if len(violations) != 2 {
		t.Fatalf("violations = %+v", violations)
	}
	if violations[0].ComponentKind != common.ComponentKindImage || violations[1].ComponentKind != common.ComponentKindService {
		t.Fatalf("violation order = %+v", violations)
	}
	if !slices.Equal(violations[1].Result.Reasons, []inferencepolicy.Reason{inferencepolicy.ReasonServiceGPUCountOutsideScope}) {
		t.Fatalf("service reasons = %v", violations[1].Result.Reasons)
	}
}

func TestInferencePolicyGuard_DeduplicatesImageReasonsForDependentService(t *testing.T) {
	image := unsupportedImage(common.ActionCreate)
	service := types.Service{
		ID:       "srv-api",
		OnDeploy: common.ActionCreate,
		Plan: types.ServiceConfig{
			ImageID:            image.ID,
			InstanceType:       "g5.xlarge",
			GPU:                qualifiedPolicyGPU(),
			Architecture:       inferencepolicy.ArchitectureX8664,
			Accelerator:        inferencepolicy.AcceleratorNVIDIA,
			TensorParallelSize: 1,
		},
	}
	project := projectWithImages(image)
	project.Services = []types.Service{service}
	execPlan := &planner.ExecutionPlan{Diff: &planner.DiffResult{
		Images:   planner.ImageDiff{ToBuild: []plan.Image{image}},
		Services: planner.ServiceDiff{ToCreate: []types.Service{service}},
	}}

	violations := PendingInferencePolicyViolations(project, execPlan)
	if len(violations) != 1 || violations[0].ComponentKind != common.ComponentKindImage {
		t.Fatalf("violations = %+v", violations)
	}

	image = supportedImage("img-arm", common.ActionCreate)
	image.Resolved.Architecture = "arm64"
	service.Plan.ImageID = image.ID
	project = projectWithImages(image)
	project.Services = []types.Service{service}
	execPlan = &planner.ExecutionPlan{Diff: &planner.DiffResult{
		Images:   planner.ImageDiff{ToBuild: []plan.Image{image}},
		Services: planner.ServiceDiff{ToCreate: []types.Service{service}},
	}}
	violations = PendingInferencePolicyViolations(project, execPlan)
	if len(violations) != 1 || violations[0].ComponentKind != common.ComponentKindImage {
		t.Fatalf("architecture violations = %+v", violations)
	}
}

func TestOrchestratorRejectsUnsupportedRuntimeBeforeDeployOrSimulation(t *testing.T) {
	image := unsupportedImage(common.ActionCreate)
	project := projectWithImages(image)
	execPlan := &planner.ExecutionPlan{Diff: &planner.DiffResult{Images: planner.ImageDiff{ToBuild: []plan.Image{image}}}}

	for _, tc := range []struct {
		name string
		run  func(*Orchestrator) error
	}{
		{name: "deploy", run: func(o *Orchestrator) error { return o.DeployPlan(context.Background()) }},
		{name: "dry run", run: func(o *Orchestrator) error { return o.SimulateDeployPlan(context.Background()) }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			o := &Orchestrator{Project: project, ExecutionPlan: execPlan, renderer: render.NewRenderer()}
			err := tc.run(o)
			var policyErr *InferencePolicyError
			if !errors.As(err, &policyErr) {
				t.Fatalf("error = %v, want InferencePolicyError", err)
			}
		})
	}
}

func TestInferencePolicyGuard_RejectsImageInstanceBeforeExecution(t *testing.T) {
	tests := []struct {
		name   string
		mutate func(*plan.ImageResolution)
		reason inferencepolicy.Reason
	}{
		{name: "CPU", mutate: func(r *plan.ImageResolution) { r.Accelerator = "cpu" }, reason: inferencepolicy.ReasonImageAcceleratorOutsideScope},
		{name: "AMD", mutate: func(r *plan.ImageResolution) { r.Accelerator = "amd" }, reason: inferencepolicy.ReasonImageAcceleratorOutsideScope},
		{name: "ARM", mutate: func(r *plan.ImageResolution) { r.Architecture = "arm64" }, reason: inferencepolicy.ReasonImageArchitectureOutsideScope},
		{name: "multi GPU", mutate: func(r *plan.ImageResolution) { r.GPU.Count = 4 }, reason: inferencepolicy.ReasonImageGPUCountOutsideScope},
		{name: "missing GPU snapshot", mutate: func(r *plan.ImageResolution) { r.GPU = nil }, reason: inferencepolicy.ReasonImageGPUCountOutsideScope},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			image := supportedImage("img-instance", common.ActionCreate)
			tt.mutate(image.Resolved)
			execPlan := &planner.ExecutionPlan{Diff: &planner.DiffResult{Images: planner.ImageDiff{ToBuild: []plan.Image{image}}}}
			violations := PendingInferencePolicyViolations(projectWithImages(image), execPlan)
			if len(violations) != 1 || !slices.Contains(violations[0].Result.Reasons, tt.reason) {
				t.Fatalf("violations = %+v", violations)
			}
			if got := violations[0].CorrectionCommand(tt.reason); got != "lvx image edit img-instance --instance-type g5.xlarge" {
				t.Fatalf("correction = %q", got)
			}
			o := &Orchestrator{Project: projectWithImages(image), ExecutionPlan: execPlan, renderer: render.NewRenderer()}
			if err := o.DeployPlan(context.Background()); err == nil {
				t.Fatal("deploy reached execution for unsupported instance")
			}
		})
	}
}

func TestInferencePolicyGuard_BlockerOmitsNonBlockingAdvisories(t *testing.T) {
	image := supportedImage("img-instance", common.ActionCreate)
	image.Resolved.Model.Source.HuggingFace = nil
	image.Resolved.GPU.Count = 4
	execPlan := &planner.ExecutionPlan{Diff: &planner.DiffResult{Images: planner.ImageDiff{ToBuild: []plan.Image{image}}}}

	violations := PendingInferencePolicyViolations(projectWithImages(image), execPlan)
	if len(violations) != 1 {
		t.Fatalf("violations = %+v", violations)
	}
	if !slices.Equal(violations[0].Result.Reasons, []inferencepolicy.Reason{inferencepolicy.ReasonImageGPUCountOutsideScope}) {
		t.Fatalf("reasons = %v", violations[0].Result.Reasons)
	}
}

func TestInferencePolicyGuard_RejectsServiceInstanceAndAllowsDelete(t *testing.T) {
	image := supportedImage("img-supported", "")
	project := projectWithImages(image)
	service := types.Service{
		ID:       "srv-multi",
		OnDeploy: common.ActionCreate,
		Plan: types.ServiceConfig{
			Name:         "multi",
			ImageID:      image.ID,
			InstanceType: "g5.12xlarge",
			GPU:          &plan.ImageGPU{InstanceType: "g5.12xlarge", Count: 4, MemoryMiB: 22888},
			Architecture: inferencepolicy.ArchitectureX8664,
			Accelerator:  inferencepolicy.AcceleratorNVIDIA,
		},
	}
	project.Services = []types.Service{service}
	execPlan := &planner.ExecutionPlan{Diff: &planner.DiffResult{Services: planner.ServiceDiff{ToCreate: []types.Service{service}}}}
	violations := PendingInferencePolicyViolations(project, execPlan)
	if len(violations) != 1 || !slices.Contains(violations[0].Result.Reasons, inferencepolicy.ReasonServiceGPUCountOutsideScope) {
		t.Fatalf("violations = %+v", violations)
	}
	if got := violations[0].CorrectionCommand(inferencepolicy.ReasonServiceGPUCountOutsideScope); got != "lvx service edit srv-multi --instance-type g5.xlarge" {
		t.Fatalf("correction = %q", got)
	}

	service.OnDeploy = common.ActionDelete
	project.Services = []types.Service{service}
	deletePlan := &planner.ExecutionPlan{Diff: &planner.DiffResult{Services: planner.ServiceDiff{ToDestroy: []types.Service{service}}}}
	if got := PendingInferencePolicyViolations(project, deletePlan); len(got) != 0 {
		t.Fatalf("delete violations = %+v", got)
	}
}

func TestInferencePolicyGuard_RejectsUnsupportedTensorParallelAndAllowsDelete(t *testing.T) {
	image := supportedImage("img-supported", "")
	service := types.Service{
		ID:       "srv-tp",
		OnDeploy: common.ActionCreate,
		Plan: types.ServiceConfig{
			Name:               "unsupported-tp",
			ImageID:            image.ID,
			InstanceType:       "g5.xlarge",
			GPU:                qualifiedPolicyGPU(),
			Architecture:       inferencepolicy.ArchitectureX8664,
			Accelerator:        inferencepolicy.AcceleratorNVIDIA,
			TensorParallelSize: 4,
		},
	}
	project := projectWithImages(image)
	project.Services = []types.Service{service}
	execPlan := &planner.ExecutionPlan{Diff: &planner.DiffResult{Services: planner.ServiceDiff{ToCreate: []types.Service{service}}}}
	violations := PendingInferencePolicyViolations(project, execPlan)
	if len(violations) != 1 || !slices.Contains(violations[0].Result.Reasons, inferencepolicy.ReasonServiceTensorParallelOutsideScope) {
		t.Fatalf("violations = %+v", violations)
	}
	if got := violations[0].CorrectionCommand(inferencepolicy.ReasonServiceTensorParallelOutsideScope); got != "lvx service delete srv-tp --cascade" {
		t.Fatalf("correction = %q", got)
	}

	service.OnDeploy = common.ActionDelete
	project.Services = []types.Service{service}
	deletePlan := &planner.ExecutionPlan{Diff: &planner.DiffResult{Services: planner.ServiceDiff{ToDestroy: []types.Service{service}}}}
	if got := PendingInferencePolicyViolations(project, deletePlan); len(got) != 0 {
		t.Fatalf("delete violations = %+v", got)
	}
}

func TestInferencePolicyGuard_AllowsUnsupportedImageDelete(t *testing.T) {
	image := supportedImage("img-multi", common.ActionDelete)
	image.Resolved.GPU.Count = 4
	project := projectWithImages(image)
	stateProject := projectWithImageState(readyImageState(image.ID, image.Resolved.Fingerprint))
	execPlan, err := planner.BuildExecutionPlan(project, stateProject, planner.ExecutionPlanOptions{Mode: planner.PlanModeLocal})
	if err != nil {
		t.Fatal(err)
	}
	if got := PendingInferencePolicyViolations(project, execPlan); len(got) != 0 {
		t.Fatalf("delete violations = %+v", got)
	}
}

func TestInferencePolicyGuard_RejectsOlderServiceMissingInstanceFacts(t *testing.T) {
	image := supportedImage("img-supported", "")
	service := types.Service{
		ID:       "srv-older",
		OnDeploy: common.ActionCreate,
		Plan: types.ServiceConfig{
			ImageID:      image.ID,
			InstanceType: "g5.xlarge",
			GPU:          qualifiedPolicyGPU(),
		},
	}
	project := projectWithImages(image)
	project.Services = []types.Service{service}
	execPlan := &planner.ExecutionPlan{Diff: &planner.DiffResult{Services: planner.ServiceDiff{ToCreate: []types.Service{service}}}}
	violations := PendingInferencePolicyViolations(project, execPlan)
	if len(violations) != 1 ||
		!slices.Contains(violations[0].Result.Reasons, inferencepolicy.ReasonServiceAcceleratorOutsideScope) ||
		!slices.Contains(violations[0].Result.Reasons, inferencepolicy.ReasonServiceArchitectureOutsideScope) {
		t.Fatalf("violations = %+v", violations)
	}
}

func unsupportedImage(action common.Action) plan.Image {
	return plan.Image{
		Component:    plan.Component{ID: "img-unsupported", Name: "unsupported", OnDeploy: action},
		InstanceType: "g5.xlarge",
		Resolved: &plan.ImageResolution{
			Fingerprint:  "sha256:unsupported",
			Runtime:      plan.ImageRuntimeSnapshot{Type: plan.RuntimeType("vllm-omni")},
			GPU:          qualifiedPolicyGPU(),
			Architecture: inferencepolicy.ArchitectureX8664,
			Accelerator:  inferencepolicy.AcceleratorNVIDIA,
		},
	}
}

func supportedImage(id string, action common.Action) plan.Image {
	return plan.Image{
		Component:    plan.Component{ID: id, Name: "supported", OnDeploy: action},
		InstanceType: "g5.xlarge",
		Resolved: &plan.ImageResolution{
			Fingerprint:  "sha256:supported",
			Runtime:      plan.ImageRuntimeSnapshot{Type: plan.RuntimeTypeVLLM},
			GPU:          qualifiedPolicyGPU(),
			Architecture: inferencepolicy.ArchitectureX8664,
			Accelerator:  inferencepolicy.AcceleratorNVIDIA,
		},
	}
}

func qualifiedPolicyGPU() *plan.ImageGPU {
	return &plan.ImageGPU{InstanceType: "g5.xlarge", Model: "A10G", Count: 1, MemoryMiB: 22888, VCPU: 4}
}

func readyImageState(id, fingerprint string) state.Image {
	return state.Image{
		Component: state.ComponentID(id),
		Status:    state.ImageStatusReady,
		Build:     state.ImageBuild{Destination: state.ImageDestination{Fingerprint: fingerprint}},
	}
}

func projectWithImages(images ...plan.Image) *types.Project {
	return &types.Project{Assets: types.ProjectAssets{Images: images}}
}

func projectWithImageState(images ...state.Image) *types.Project {
	return &types.Project{Assets: types.ProjectAssets{StateImages: images}}
}
