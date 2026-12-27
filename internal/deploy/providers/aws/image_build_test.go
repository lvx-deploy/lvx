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
	"slices"
	"strings"
	"testing"

	"lvx-deploy/internal/deploy/providers/aws/workers/imagebuild"
	"lvx-deploy/internal/types/common"
	"lvx-deploy/internal/types/plan"
	"lvx-deploy/internal/types/state"
)

const testECRRegistry = "111122223333.dkr.ecr.us-west-2.amazonaws.com"

func TestBuildImageAMIDestinationEmbeddedRuntime(t *testing.T) {
	t.Parallel()

	img := plan.Image{
		Component:    plan.Component{ID: "img-test1234"},
		ModelID:      "mdl-abc12345",
		InstanceType: "g5.xlarge",
		Resolved: &plan.ImageResolution{
			Fingerprint:  "sha256:abc",
			BundleName:   "TinyLlama/vllm@v0.27.1/x86_64",
			Architecture: "x86_64",
			Accelerator:  plan.ImageAcceleratorNVIDIA,
			Runtime: plan.ImageRuntimeSnapshot{
				Type:             plan.RuntimeTypeVLLM,
				Tag:              "v0.27.1",
				Digest:           "sha256:runtime",
				UpstreamImageRef: "docker.io/vllm/vllm-openai",
			},
		},
	}
	model := state.Model{
		Component: state.Component{ID: "mdl-abc12345"},
		Status:    state.ModelStatusReady,
	}

	dest, err := imagebuild.BuildImageAMIDestination(imagebuild.ImageBuildDestinationParams{
		ProjectID:     "prj-test1234",
		Image:         img,
		Bucket:        "bucket",
		Region:        "us-west-2",
		RegistryURI:   testECRRegistry,
		StateModel:    model,
		HasStateModel: true,
	})
	if err != nil {
		t.Fatalf("imagebuild.BuildImageAMIDestination: %v", err)
	}
	if dest.RuntimeType != string(plan.RuntimeTypeVLLM) {
		t.Fatalf("RuntimeType = %q, want %q", dest.RuntimeType, plan.RuntimeTypeVLLM)
	}
	wantURI := testECRRegistry + "/lvx-deploy/prj-test1234/rt/vllm/vllm-openai@sha256:runtime"
	if dest.CachedImageURI != wantURI {
		t.Fatalf("CachedImageURI = %q, want %q", dest.CachedImageURI, wantURI)
	}
	if dest.ModelAcquisition != common.ImageModelAcquisitionS3Cached {
		t.Fatalf("ModelAcquisition = %q, want s3_cached", dest.ModelAcquisition)
	}
	wantStart := []string{"/opt/lvx/model"}
	if !slices.Equal(dest.ContainerStartCommand, wantStart) {
		t.Fatalf("ContainerStartCommand = %v, want %v", dest.ContainerStartCommand, wantStart)
	}

	img.Inference.RuntimeArgs = map[string]string{"max-model-len": "8192"}
	img.Resolved.Inference = img.Inference
	params := imagebuild.ImageBuildDestinationParams{ProjectID: "prj-test1234", Image: img, Bucket: "bucket", Region: "us-west-2", RegistryURI: testECRRegistry, StateModel: model, HasStateModel: true}
	dest, err = imagebuild.BuildImageAMIDestination(params)
	if err != nil || !slices.Equal(dest.ContainerStartCommand, []string{"/opt/lvx/model", "--max-model-len=8192"}) {
		t.Fatalf("context command = %v, error %v", dest.ContainerStartCommand, err)
	}
	params.Image.Inference.RuntimeArgs = map[string]string{"max-model-len": "4096"}
	if _, err = imagebuild.BuildImageAMIDestination(params); err == nil {
		t.Fatal("inconsistent plan and snapshot must be rejected")
	}
	params.Image.Inference.RuntimeArgs = map[string]string{"max-model-len": "8192"}
	params.Image.Resolved.Model.Source = common.ModelSource{HuggingFace: &common.ModelSourceHuggingFace{PipelineTag: "image-text-to-text", Config: &common.HFModelConfig{Architectures: []string{"Qwen3_5ForConditionalGeneration"}, ModelType: "qwen3_5", TextModelType: "qwen3_5_text"}}}
	params.Image.Resolved.Runtime.Tag = "v0.34.0"
	params.Image.Resolved.TextOnly = true
	params.Image.Resolved.ReasoningParser = "qwen3"
	dest, err = imagebuild.BuildImageAMIDestination(params)
	if err != nil || !slices.Equal(dest.ContainerStartCommand, []string{"/opt/lvx/model", "--max-model-len=8192", "--language-model-only", "--disable-mm-embeds", "--reasoning-parser", "qwen3"}) {
		t.Fatalf("text-only command = %v, error %v", dest.ContainerStartCommand, err)
	}
	params.Image.Inference.RuntimeArgs["max-num-seqs"] = "128"
	params.Image.Resolved.Inference = params.Image.Inference

	for _, instanceType := range []string{"g6.2xlarge", "g5.xlarge", "g6e.2xlarge"} {
		params.Image.InstanceType = instanceType
		dest, err = imagebuild.BuildImageAMIDestination(params)
		if err != nil || !slices.Equal(dest.ContainerStartCommand, []string{"/opt/lvx/model", "--max-model-len=8192", "--max-num-seqs=128", "--language-model-only", "--disable-mm-embeds", "--reasoning-parser", "qwen3"}) {
			t.Fatalf("%s pinned scheduler command = %v, error %v", instanceType, dest.ContainerStartCommand, err)
		}
	}
	params.Image.Resolved.Inference.RuntimeArgs = common.RuntimeArgs{"max-num-seqs": "256"}
	if _, err = imagebuild.BuildImageAMIDestination(params); err == nil {
		t.Fatal("edited scheduler setting must be rejected")
	}
	params.Image.Inference.RuntimeArgs["max-num-seqs"] = "64"
	params.Image.Inference.RuntimeArgs["gpu-memory-utilization"] = "0.9"
	params.Image.Resolved.Inference = params.Image.Inference

	dest, err = imagebuild.BuildImageAMIDestination(params)
	if err != nil || !slices.Equal(dest.ContainerStartCommand, []string{"/opt/lvx/model", "--gpu-memory-utilization=0.9", "--max-model-len=8192", "--max-num-seqs=64", "--language-model-only", "--disable-mm-embeds", "--reasoning-parser", "qwen3"}) {
		t.Fatalf("explicit settings must preserve media controls: %v, %v", dest.ContainerStartCommand, err)
	}
	params.Image.Inference.RuntimeArgs = common.RuntimeArgs{"future-switch": "", "opaque": `{"text":"a, b=c --port=1"}`, "literal-zero": "0"}
	params.Image.Resolved.Inference = params.Image.Inference
	dest, err = imagebuild.BuildImageAMIDestination(params)
	want := []string{"/opt/lvx/model", "--future-switch", "--literal-zero=0", `--opaque={"text":"a, b=c --port=1"}`, "--language-model-only", "--disable-mm-embeds", "--reasoning-parser", "qwen3"}
	if err != nil || !slices.Equal(dest.ContainerStartCommand, want) {
		t.Fatalf("argument boundaries: %q, %v", dest.ContainerStartCommand, err)
	}
	params.Image.Resolved.TextOnly = false
	if _, err = imagebuild.BuildImageAMIDestination(params); err == nil {
		t.Fatal("missing derived text-only setting must be rejected")
	}
}

func TestBuildImageAMIDestinationRejectsNonCatalogRuntime(t *testing.T) {
	t.Parallel()

	img := plan.Image{
		Component:    plan.Component{ID: "img-test1234"},
		ModelID:      "mdl-abc12345",
		InstanceType: "g5.xlarge",
		Resolved: &plan.ImageResolution{
			Fingerprint:  "sha256:abc",
			BundleName:   "org/omni-model/vllm-omni@v0.21.0/x86_64",
			Architecture: "x86_64",
			Accelerator:  plan.ImageAcceleratorNVIDIA,
			Runtime: plan.ImageRuntimeSnapshot{
				Type:             plan.RuntimeType("vllm-omni"),
				Tag:              "v0.21.0",
				Digest:           "sha256:runtime",
				UpstreamImageRef: "docker.io/vllm/vllm-omni",
			},
		},
	}
	model := state.Model{
		Component: state.Component{ID: "mdl-abc12345"},
		Status:    state.ModelStatusReady,
	}

	_, err := imagebuild.BuildImageAMIDestination(imagebuild.ImageBuildDestinationParams{
		ProjectID:     "prj-test1234",
		Image:         img,
		Bucket:        "bucket",
		Region:        "us-west-2",
		RegistryURI:   testECRRegistry,
		StateModel:    model,
		HasStateModel: true,
	})
	if err == nil || !strings.Contains(err.Error(), `runtime "vllm-omni" not found in catalog`) {
		t.Fatalf("expected non-catalog runtime rejection, got %v", err)
	}
}

func TestBuildImageAMIDestinationIntegratedHF(t *testing.T) {
	t.Parallel()

	img := plan.Image{
		Component:    plan.Component{ID: "img-test1234"},
		ModelID:      "mdl-abc12345",
		InstanceType: "g5.xlarge",
		Resolved: &plan.ImageResolution{
			Fingerprint:  "sha256:abc",
			BundleName:   "TinyLlama/vllm@v0.27.1/x86_64",
			Architecture: "x86_64",
			Accelerator:  plan.ImageAcceleratorNVIDIA,
			Model: plan.ImageModelSnapshot{
				Source: common.ModelSource{
					Type: common.ModelSourceTypeHuggingFace,
					HuggingFace: &common.ModelSourceHuggingFace{
						RepoID:   "TinyLlama/TinyLlama-1.1B-Chat-v1.0",
						Revision: "main",
					},
				},
			},
			Runtime: plan.ImageRuntimeSnapshot{
				Type:             plan.RuntimeTypeVLLM,
				Tag:              "v0.27.1",
				Digest:           "sha256:runtime",
				UpstreamImageRef: "docker.io/vllm/vllm-openai",
			},
		},
	}

	dest, err := imagebuild.BuildImageAMIDestination(imagebuild.ImageBuildDestinationParams{
		ProjectID:   "prj-test1234",
		Image:       img,
		Bucket:      "bucket",
		Region:      "us-west-2",
		RegistryURI: testECRRegistry,
	})
	if err != nil {
		t.Fatalf("imagebuild.BuildImageAMIDestination: %v", err)
	}
	if dest.ModelAcquisition != common.ImageModelAcquisitionHuggingFace {
		t.Fatalf("ModelAcquisition = %q, want hugging_face", dest.ModelAcquisition)
	}
	if dest.ModelSource == nil {
		t.Fatal("expected model source for HF acquisition")
	}
	if dest.StagingModelID != "mdl-abc12345" {
		t.Fatalf("StagingModelID = %q", dest.StagingModelID)
	}
}

func TestNewBuildTaskDestinationRuntimeType(t *testing.T) {
	t.Parallel()

	img := plan.Image{
		Component:    plan.Component{ID: "img-test1234"},
		ModelID:      "mdl-abc12345",
		InstanceType: "g5.xlarge",
		Resolved: &plan.ImageResolution{
			Fingerprint:  "sha256:abc",
			BundleName:   "TinyLlama/vllm@v0.27.1/x86_64",
			Architecture: "x86_64",
			Accelerator:  plan.ImageAcceleratorNVIDIA,
			Runtime: plan.ImageRuntimeSnapshot{
				Type:             plan.RuntimeTypeVLLM,
				Tag:              "v0.27.1",
				Digest:           "sha256:runtime",
				UpstreamImageRef: "docker.io/vllm/vllm-openai",
			},
		},
	}
	stateModels := []state.Model{{
		Component: state.Component{ID: "mdl-abc12345"},
		Status:    state.ModelStatusReady,
	}}

	task, err := imagebuild.NewBuildTask("prj-test1234", img, "bucket", "us-west-2", testECRRegistry, stateModels)
	if err != nil {
		t.Fatalf("imagebuild.NewBuildTask: %v", err)
	}
	if task.Destination.Type != common.StagingDestinationTypeAMI || task.Destination.AMI == nil {
		t.Fatalf("task destination = %#v", task.Destination)
	}
	if task.Destination.AMI.RuntimeType != "vllm" {
		t.Fatalf("destination runtime_type = %q, want vllm", task.Destination.AMI.RuntimeType)
	}
	if task.ImageID != "img-test1234" {
		t.Fatalf("ImageID = %q", task.ImageID)
	}
}

func TestImageBuildTaskNeedsHFToken(t *testing.T) {
	t.Parallel()

	task := &common.StagingTask{
		Destination: common.StagingTaskDestination{
			Type: common.StagingDestinationTypeAMI,
			AMI: &common.StagingDestinationAMI{
				ModelAcquisition: common.ImageModelAcquisitionHuggingFace,
			},
		},
	}
	if !imagebuild.ImageBuildTaskNeedsHFToken(task) {
		t.Fatal("expected HF token requirement")
	}
}

func TestSyncImageBuildDestinationPreservesCleanupArtifacts(t *testing.T) {
	t.Parallel()

	image := state.Image{}
	destination := &common.StagingDestinationAMI{
		Provider:            "aws",
		AMIID:               "ami-test1234",
		RootSnapshotIDs:     []string{"snap-test1234"},
		Fingerprint:         "sha256:test",
		BuiltAt:             "2026-10-31T00:00:00Z",
		ModelAcquisition:    common.ImageModelAcquisitionHuggingFace,
		ContainerPort:       8000,
		ListenPort:          8080,
		ContainerHealthPath: "/health",
		LaunchCommand:       "docker start lvx-srv",
		BundleName:          "Qwen/vllm@v0.32.0/x86_64",
	}

	imagebuild.SyncImageBuildDestination(&image, destination)
	if image.Build.Destination.AMIID != destination.AMIID ||
		!slices.Equal(image.Build.Destination.RootSnapshotIDs, destination.RootSnapshotIDs) ||
		image.Build.Destination.ModelAcquisition != destination.ModelAcquisition ||
		image.Build.Destination.ListenPort != destination.ListenPort ||
		image.BundleName != destination.BundleName {
		t.Fatalf("destination was not fully synchronized: %+v", image)
	}

	destination.RootSnapshotIDs[0] = "snap-mutated"
	if image.Build.Destination.RootSnapshotIDs[0] != "snap-test1234" {
		t.Fatal("destination snapshot IDs alias the mutable task slice")
	}
}

func TestBuildProjectImageBuildWorkerPolicyIncludesPullThroughCacheActions(t *testing.T) {
	t.Parallel()

	got := buildProjectImageBuildWorkerPolicy("lvx-bucket", "prj-test1234", "")
	for _, action := range []string{
		"ecr:CreateRepository",
		"ecr:BatchImportUpstreamImage",
	} {
		if !strings.Contains(got, action) {
			t.Fatalf("expected %q in image build worker policy", action)
		}
	}
}
