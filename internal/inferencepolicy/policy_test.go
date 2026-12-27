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

package inferencepolicy

import (
	"slices"
	"testing"
)

func TestClassifyCoreOutcomes(t *testing.T) {
	supported := supportedInput()
	tests := []struct {
		name               string
		mutate             func(*Input)
		want               Classification
		wantReason         Reason
		unsupportedValues  bool
		unsupportedPending bool
	}{
		{name: "supported", want: Supported},
		{name: "explicit missing metadata", mutate: func(in *Input) {
			in.Runtime.Explicit = true
			in.Model = Model{}
		}, want: Unverified, wantReason: ReasonPipelineMetadataUnverified},
		{name: "implicit missing metadata", mutate: func(in *Input) {
			in.Model = Model{}
		}, want: Unsupported, wantReason: ReasonPipelineMetadataRequiresExplicit, unsupportedValues: true, unsupportedPending: true},
		{name: "explicit non-default version", mutate: func(in *Input) {
			in.Runtime.Version = "v0.12.0"
			in.Runtime.VersionExplicit = true
		}, want: Unverified, wantReason: ReasonRuntimeVersionUnverified},
		{name: "omni retry", mutate: func(in *Input) {
			in.Runtime.ID = "vllm-omni"
			in.Action = ActionRetry
		}, want: Unsupported, wantReason: ReasonRuntimeOutsideScope, unsupportedValues: true, unsupportedPending: true},
		{name: "known non-text pipeline", mutate: func(in *Input) {
			in.Model.PipelineTag = "text-to-video"
		}, want: Unsupported, wantReason: ReasonPipelineOutsideScope, unsupportedValues: true, unsupportedPending: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			input := supported
			if tt.mutate != nil {
				tt.mutate(&input)
			}
			got := Classify(input)
			if got.Classification != tt.want || got.UnsupportedValues != tt.unsupportedValues || got.UnsupportedPendingWork != tt.unsupportedPending {
				t.Fatalf("Classify() = %+v", got)
			}
			if tt.wantReason != "" && !slices.Contains(got.Reasons, tt.wantReason) {
				t.Fatalf("reasons = %v, want %q", got.Reasons, tt.wantReason)
			}
		})
	}
}

// TestClassifyTruthTable is the v0.1 release contract. Every configuration
// class is exercised across inference work, dormant state, and cleanup work.
func TestClassifyTruthTable(t *testing.T) {
	configurations := []struct {
		name       string
		base       Classification
		wantReason Reason
		mutate     func(*Input)
	}{
		{name: "supported", base: Supported},
		{name: "unverified missing pipeline metadata", base: Unverified, wantReason: ReasonPipelineMetadataUnverified, mutate: func(in *Input) {
			in.Runtime.Explicit = true
			in.Model = Model{}
		}},
		{name: "unverified runtime version", base: Unverified, wantReason: ReasonRuntimeVersionUnverified, mutate: func(in *Input) {
			in.Runtime.Version = "v0.12.0"
			in.Runtime.VersionExplicit = true
		}},
		{name: "implicit missing pipeline metadata", base: Unsupported, wantReason: ReasonPipelineMetadataRequiresExplicit, mutate: func(in *Input) {
			in.Model = Model{}
		}},
		{name: "unsupported omni runtime", base: Unsupported, wantReason: ReasonRuntimeOutsideScope, mutate: func(in *Input) {
			in.Runtime.ID = "vllm-omni"
		}},
		{name: "non-text pipeline", base: Unsupported, wantReason: ReasonPipelineOutsideScope, mutate: func(in *Input) {
			in.Model.PipelineTag = "text-to-video"
		}},
		{name: "image instance", base: Unsupported, wantReason: ReasonImageGPUCountOutsideScope, mutate: func(in *Input) {
			in.Image.BuildWorkerGPUCount = 4
		}},
		{name: "service instance", base: Unsupported, wantReason: ReasonServiceGPUCountOutsideScope, mutate: func(in *Input) {
			in.Service.FleetGPUCount = 8
		}},
		{name: "unsupported tensor parallel size", base: Unsupported, wantReason: ReasonServiceTensorParallelOutsideScope, mutate: func(in *Input) {
			in.Service.TensorParallelSize = 4
		}},
	}
	actions := []struct {
		action  Action
		pending bool
		cleanup bool
	}{
		{action: ActionCreate, pending: true},
		{action: ActionUpdate, pending: true},
		{action: ActionRetry, pending: true},
		{action: ActionNoop},
		{action: ActionDelete, cleanup: true},
		{action: ActionCancel, cleanup: true},
		{action: ActionProjectCascadeDelete, cleanup: true},
	}

	for _, config := range configurations {
		for _, action := range actions {
			t.Run(config.name+"/"+string(action.action), func(t *testing.T) {
				input := supportedInput()
				if config.mutate != nil {
					config.mutate(&input)
				}
				input.Action = action.action

				wantClassification := config.base
				unsupportedValues := config.base == Unsupported
				if unsupportedValues && !action.pending {
					wantClassification = UnsupportedCleanupOnly
				}
				got := Classify(input)
				if got.Classification != wantClassification ||
					got.UnsupportedValues != unsupportedValues ||
					got.PendingInferenceWork != action.pending ||
					got.CleanupWork != action.cleanup ||
					got.UnsupportedPendingWork != (unsupportedValues && action.pending) {
					t.Fatalf("Classify() = %+v; want classification=%q unsupported=%v pending=%v cleanup=%v",
						got, wantClassification, unsupportedValues, action.pending, action.cleanup)
				}
				if config.wantReason != "" && !slices.Contains(got.Reasons, config.wantReason) {
					t.Fatalf("reasons = %v, want %q", got.Reasons, config.wantReason)
				}
			})
		}
	}
}

func TestClassifyInstanceFacts(t *testing.T) {
	tests := []struct {
		name       string
		mutate     func(*Input)
		wantReason Reason
	}{
		{name: "CPU image", mutate: func(in *Input) { in.Image.Accelerator = "cpu" }, wantReason: ReasonImageAcceleratorOutsideScope},
		{name: "ARM image", mutate: func(in *Input) { in.Image.Architecture = "arm64" }, wantReason: ReasonImageArchitectureOutsideScope},
		{name: "multi GPU image", mutate: func(in *Input) { in.Image.BuildWorkerGPUCount = 4 }, wantReason: ReasonImageGPUCountOutsideScope},
		{name: "CPU service", mutate: func(in *Input) { in.Service.Accelerator = "cpu" }, wantReason: ReasonServiceAcceleratorOutsideScope},
		{name: "ARM service", mutate: func(in *Input) { in.Service.Architecture = "arm64" }, wantReason: ReasonServiceArchitectureOutsideScope},
		{name: "architecture mismatch", mutate: func(in *Input) { in.Service.ImageArchitecture = "arm64" }, wantReason: ReasonServiceImageArchitectureMismatch},
		{name: "unknown image architecture", mutate: func(in *Input) { in.Service.ImageArchitecture = "" }, wantReason: ReasonServiceImageArchitectureUnknown},
		{name: "multi GPU service", mutate: func(in *Input) { in.Service.FleetGPUCount = 8 }, wantReason: ReasonServiceGPUCountOutsideScope},
		{name: "tensor parallel service", mutate: func(in *Input) { in.Service.TensorParallelSize = 4 }, wantReason: ReasonServiceTensorParallelOutsideScope},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			input := supportedInput()
			tt.mutate(&input)
			got := Classify(input)
			if got.Classification != Unsupported || !slices.Contains(got.Reasons, tt.wantReason) {
				t.Fatalf("Classify() = %+v", got)
			}
		})
	}
}

func TestClassifyExplicitDefaultVersionIsSupported(t *testing.T) {
	input := supportedInput()
	input.Runtime.Version = "0.11.0"
	input.Runtime.DefaultVersion = "v0.11.0"
	input.Runtime.VersionExplicit = true
	if got := Classify(input); got.Classification != Supported {
		t.Fatalf("Classify() = %+v", got)
	}
}

func TestClassifyUnknownActionIsNotAnUnsupportedConfigurationValue(t *testing.T) {
	input := supportedInput()
	input.Action = "replace"
	got := Classify(input)
	if got.Classification != Unsupported || got.UnsupportedValues || got.UnsupportedPendingWork {
		t.Fatalf("Classify() = %+v", got)
	}
	if !slices.Contains(got.Reasons, ReasonActionUnknown) {
		t.Fatalf("reasons = %v", got.Reasons)
	}
}

func supportedInput() Input {
	return Input{
		Runtime: Runtime{ID: RuntimeVLLM, Version: "v0.11.0", DefaultVersion: "v0.11.0"},
		Model:   Model{PipelineMetadataAvailable: true, PipelineTag: PipelineTextGeneration},
		Image:   &Image{Accelerator: AcceleratorNVIDIA, Architecture: ArchitectureX8664, BuildWorkerGPUCount: 1},
		Service: &Service{Accelerator: AcceleratorNVIDIA, Architecture: ArchitectureX8664, ImageArchitecture: ArchitectureX8664, FleetGPUCount: 1},
		Action:  ActionCreate,
	}
}
