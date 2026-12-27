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

package deploycommand

import (
	"bytes"
	"errors"
	"strings"
	"testing"

	"lvx-deploy/internal/clioutput"
	"lvx-deploy/internal/deploy"
	"lvx-deploy/internal/inferencepolicy"
	"lvx-deploy/internal/types/common"
)

func TestPresentInferencePolicyBlockers_UsesCentralMessageAndSafeCleanup(t *testing.T) {
	input := inferencepolicy.Input{
		Runtime: inferencepolicy.Runtime{ID: "vllm-omni"},
		Model: inferencepolicy.Model{
			PipelineMetadataAvailable: true,
			PipelineTag:               inferencepolicy.PipelineTextGeneration,
		},
		Action: inferencepolicy.ActionRetry,
	}
	policyErr := &deploy.InferencePolicyError{Violations: []deploy.InferencePolicyViolation{{
		ComponentKind: common.ComponentKindImage,
		ComponentID:   "img-unsupported",
		ComponentName: "unsupported",
		Input:         input,
		Result:        inferencepolicy.Classify(input),
	}}}
	var stdout, stderr bytes.Buffer
	presenter := clioutput.NewTestConsolePresenter(&stdout, &stderr)
	err := PresentInferencePolicyBlockers(presenter, policyErr)
	var displayed *clioutput.DisplayedError
	if !errors.As(err, &displayed) {
		t.Fatalf("error = %v, want DisplayedError", err)
	}
	out := stdout.String() + stderr.String()
	for _, want := range []string{
		"Image unsupported (img-unsupported)",
		"runtime vllm-omni",
		"which LVX Deploy cannot deploy",
		"lvx image delete img-unsupported --cascade",
	} {
		if !strings.Contains(out, want) {
			t.Fatalf("missing %q in:\n%s", want, out)
		}
	}
	for _, unwanted := range []string{"lvx-plan.yaml", "lvx-state.yaml", "--runtime vllm"} {
		if strings.Contains(out, unwanted) {
			t.Fatalf("unsafe correction %q in:\n%s", unwanted, out)
		}
	}
}

func TestPresentInferencePolicyBlockers_InstanceCorrection(t *testing.T) {
	input := inferencepolicy.Input{
		Runtime: inferencepolicy.Runtime{ID: inferencepolicy.RuntimeVLLM, Explicit: true},
		Model:   inferencepolicy.Model{PipelineMetadataAvailable: true, PipelineTag: inferencepolicy.PipelineTextGeneration},
		Image: &inferencepolicy.Image{
			Accelerator:         inferencepolicy.AcceleratorNVIDIA,
			Architecture:        inferencepolicy.ArchitectureX8664,
			BuildWorkerGPUCount: 4,
		},
		Action: inferencepolicy.ActionCreate,
	}
	policyErr := &deploy.InferencePolicyError{Violations: []deploy.InferencePolicyViolation{{
		ComponentKind: common.ComponentKindImage,
		ComponentID:   "img-multi",
		ComponentName: "multi",
		Input:         input,
		Result:        inferencepolicy.Classify(input),
	}}}
	var stdout, stderr bytes.Buffer
	err := PresentInferencePolicyBlockers(clioutput.NewTestConsolePresenter(&stdout, &stderr), policyErr)
	var displayed *clioutput.DisplayedError
	if !errors.As(err, &displayed) {
		t.Fatalf("error = %v, want DisplayedError", err)
	}
	out := stdout.String() + stderr.String()
	for _, want := range []string{
		"uses incompatible image-build instance",
		"4 image-build GPUs",
		"lvx image edit img-multi --instance-type g5.xlarge",
	} {
		if !strings.Contains(out, want) {
			t.Fatalf("missing %q in:\n%s", want, out)
		}
	}
}

func TestPresentInferencePolicyBlockers_AggregatesAllViolations(t *testing.T) {
	imageInput := inferencepolicy.Input{
		Runtime: inferencepolicy.Runtime{ID: inferencepolicy.RuntimeVLLM, Explicit: true},
		Model:   inferencepolicy.Model{PipelineMetadataAvailable: true, PipelineTag: inferencepolicy.PipelineTextGeneration},
		Image: &inferencepolicy.Image{
			Accelerator:         inferencepolicy.AcceleratorNVIDIA,
			Architecture:        inferencepolicy.ArchitectureX8664,
			BuildWorkerGPUCount: 4,
		},
		Action: inferencepolicy.ActionCreate,
	}
	serviceInput := imageInput
	serviceInput.Image = &inferencepolicy.Image{
		Accelerator:         inferencepolicy.AcceleratorNVIDIA,
		Architecture:        inferencepolicy.ArchitectureX8664,
		BuildWorkerGPUCount: 1,
	}
	serviceInput.Service = &inferencepolicy.Service{
		Accelerator:        inferencepolicy.AcceleratorNVIDIA,
		Architecture:       inferencepolicy.ArchitectureX8664,
		ImageArchitecture:  inferencepolicy.ArchitectureX8664,
		FleetGPUCount:      1,
		TensorParallelSize: 4,
	}
	policyErr := &deploy.InferencePolicyError{Violations: []deploy.InferencePolicyViolation{
		{
			ComponentKind: common.ComponentKindImage,
			ComponentID:   "img-multi",
			ComponentName: "multi-image",
			Input:         imageInput,
			Result:        inferencepolicy.Classify(imageInput),
		},
		{
			ComponentKind: common.ComponentKindService,
			ComponentID:   "srv-tp",
			ComponentName: "unsupported-service",
			Input:         serviceInput,
			Result:        inferencepolicy.Classify(serviceInput),
		},
	}}

	var stdout, stderr bytes.Buffer
	err := PresentInferencePolicyBlockers(clioutput.NewTestConsolePresenter(&stdout, &stderr), policyErr)
	var displayed *clioutput.DisplayedError
	if !errors.As(err, &displayed) {
		t.Fatalf("error = %v, want DisplayedError", err)
	}
	out := stdout.String() + stderr.String()
	for _, want := range []string{
		"Image multi-image (img-multi)",
		"4 image-build GPUs",
		"Service unsupported-service (srv-tp)",
		"tensor parallel size 4",
	} {
		if !strings.Contains(out, want) {
			t.Fatalf("missing %q in:\n%s", want, out)
		}
	}
	if got := strings.Count(out, "uses incompatible"); got != 2 {
		t.Fatalf("blocker count = %d, output:\n%s", got, out)
	}
}
