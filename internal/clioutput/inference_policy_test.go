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

package clioutput

import (
	"strings"
	"testing"

	"lvx-deploy/internal/inferencepolicy"
)

func TestInferencePolicyMessages_RuntimeOutsideScope(t *testing.T) {
	input := policyMessageInput()
	input.Runtime.ID = "vllm-omni"
	input.Action = inferencepolicy.ActionRetry
	result := inferencepolicy.Classify(input)

	messages := InferencePolicyMessages(result, input, InferencePolicyMessageContext{
		Component: "Image q-img (img-123)",
	})
	if len(messages) != 1 {
		t.Fatalf("messages = %+v", messages)
	}
	for _, want := range []string{"Image q-img (img-123)", "runtime vllm-omni", "which LVX Deploy cannot deploy"} {
		if !strings.Contains(messages[0].Details, want) {
			t.Fatalf("missing %q:\n%s", want, messages[0].Details)
		}
	}
}

func TestInferencePolicyMessages_UnsupportedCleanupIsNonError(t *testing.T) {
	input := policyMessageInput()
	input.Runtime.ID = "vllm-omni"
	input.Action = inferencepolicy.ActionDelete
	result := inferencepolicy.Classify(input)
	messages := InferencePolicyMessages(result, input, InferencePolicyMessageContext{
		Component:       "Image q-img (img-123)",
		CleanupCommands: []string{"lvx image delete img-123", "lvx staging cancel --image img-123"},
	})
	if len(messages) != 1 || messages[0].Level != LevelHint {
		t.Fatalf("messages = %+v", messages)
	}
	for _, want := range []string{
		"Image q-img (img-123)",
		"inspection and cleanup",
		"`lvx image delete img-123`",
		"`lvx staging cancel --image img-123`",
	} {
		if !strings.Contains(messages[0].Details, want) {
			t.Fatalf("missing %q:\n%s", want, messages[0].Details)
		}
	}
}

func TestInferencePolicyMessages_PipelineOutcomes(t *testing.T) {
	t.Run("known non-text pipeline", func(t *testing.T) {
		input := policyMessageInput()
		input.Model.PipelineTag = "text-to-video"
		result := inferencepolicy.Classify(input)
		messages := InferencePolicyMessages(result, input, InferencePolicyMessageContext{Component: "Model Wan2.1"})
		if len(messages) != 1 || !strings.Contains(messages[0].Details, "pipeline text-to-video") ||
			!strings.Contains(messages[0].Details, "changing the runtime cannot enable this pipeline") {
			t.Fatalf("messages = %+v", messages)
		}
	})

	t.Run("explicit selection is unverified", func(t *testing.T) {
		input := policyMessageInput()
		input.Runtime.Explicit = true
		input.Model = inferencepolicy.Model{}
		result := inferencepolicy.Classify(input)
		messages := InferencePolicyMessages(result, input, InferencePolicyMessageContext{Component: "Image private (img-123)"})
		if len(messages) != 1 || messages[0].Level != LevelWarning ||
			!strings.Contains(messages[0].Details, "Confirm that it is a text-generation model compatible with vLLM") {
			t.Fatalf("messages = %+v", messages)
		}
	})
}

func TestInferencePolicyMessages_MissingMetadataCorrection(t *testing.T) {
	input := policyMessageInput()
	input.Model = inferencepolicy.Model{}
	result := inferencepolicy.Classify(input)
	messages := InferencePolicyMessages(result, input, InferencePolicyMessageContext{
		Component: "Model org/private-model",
		Corrections: map[inferencepolicy.Reason]string{
			inferencepolicy.ReasonPipelineMetadataRequiresExplicit: "lvx image add org/private-model --runtime vllm",
		},
	})
	if len(messages) != 1 {
		t.Fatalf("messages = %+v", messages)
	}
	for _, want := range []string{"no Hugging Face pipeline metadata", "`lvx image add org/private-model --runtime vllm`"} {
		if !strings.Contains(messages[0].Details, want) {
			t.Fatalf("missing %q: %s", want, messages[0].Details)
		}
	}
}

func TestInferencePolicyMessages_CollapsesInstanceReasons(t *testing.T) {
	input := policyMessageInput()
	input.Image = &inferencepolicy.Image{Accelerator: "cpu", Architecture: "arm64", BuildWorkerGPUCount: 4}
	input.Service = &inferencepolicy.Service{Accelerator: "cpu", Architecture: "arm64", ImageArchitecture: "x86_64", FleetGPUCount: 8, TensorParallelSize: 4}
	result := inferencepolicy.Classify(input)
	messages := InferencePolicyMessages(result, input, InferencePolicyMessageContext{
		Component: "Service audio (srv-123)",
		Corrections: map[inferencepolicy.Reason]string{
			inferencepolicy.ReasonImageAcceleratorOutsideScope:   "lvx image edit img-123 --instance-type g5.xlarge",
			inferencepolicy.ReasonServiceAcceleratorOutsideScope: "lvx service add img-123 --instance-type g5.xlarge",
		},
	})
	if len(messages) != 2 {
		t.Fatalf("messages = %+v", messages)
	}
	joined := messages[0].Details + "\n" + messages[1].Details
	for _, want := range []string{
		"accelerator cpu; architecture arm64; 4 image-build GPUs",
		"accelerator cpu; architecture arm64; service architecture arm64 does not match image architecture x86_64; 8 service GPUs; tensor parallel size 4",
		"`lvx image edit img-123 --instance-type g5.xlarge`",
		"`lvx service add img-123 --instance-type g5.xlarge`",
	} {
		if !strings.Contains(joined, want) {
			t.Fatalf("missing %q:\n%s", want, joined)
		}
	}
}

func TestInferencePolicyMessages_UnverifiedVersion(t *testing.T) {
	input := policyMessageInput()
	input.Runtime.Version = "v0.12.0"
	input.Runtime.VersionExplicit = true
	result := inferencepolicy.Classify(input)
	messages := InferencePolicyMessages(result, input, InferencePolicyMessageContext{Component: "Image q-img (img-123)"})
	if len(messages) != 1 || messages[0].Level != LevelInfo {
		t.Fatalf("messages = %+v", messages)
	}
	if !strings.Contains(messages[0].Details, "v0.12.0. The recommended default is v0.11.0") {
		t.Fatalf("details = %s", messages[0].Details)
	}
}

func policyMessageInput() inferencepolicy.Input {
	return inferencepolicy.Input{
		Runtime: inferencepolicy.Runtime{ID: "vllm", Version: "v0.11.0", DefaultVersion: "v0.11.0"},
		Model:   inferencepolicy.Model{PipelineMetadataAvailable: true, PipelineTag: "text-generation"},
		Image:   &inferencepolicy.Image{Accelerator: "nvidia", Architecture: "x86_64", BuildWorkerGPUCount: 1},
		Service: &inferencepolicy.Service{Accelerator: "nvidia", Architecture: "x86_64", ImageArchitecture: "x86_64", FleetGPUCount: 1},
		Action:  inferencepolicy.ActionCreate,
	}
}
