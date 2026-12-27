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

package instance

import (
	"strings"
	"testing"

	"lvx-deploy/internal/clioutput"
	"lvx-deploy/internal/ec2offer"
	"lvx-deploy/internal/instancepolicy"
	"lvx-deploy/internal/types/common"
	"lvx-deploy/internal/types/plan"
)

func TestInstanceSizingMessage_FitsOneGPU(t *testing.T) {
	img := imageWithStorage("g5.xlarge", 12*gibibyte)
	if _, ok := InstanceSizingMessage(img); ok {
		t.Fatal("expected no hint when the model fits one GPU")
	}
}

func TestInstanceSizingMessage_SkipsMultiGPUWhenOneGPUIsEnough(t *testing.T) {
	img := imageWithStorage("g5.12xlarge", 8*gibibyte)
	if _, ok := InstanceSizingMessage(img); ok {
		t.Fatal("expected no hint when one GPU can hold the stored size")
	}
}

func TestInstanceSizingMessage_ExceedsSingleGPUTotal(t *testing.T) {
	img := imageWithStorage("g5.xlarge", storageBytes(51.8))
	msg, ok := InstanceSizingMessage(img)
	if !ok {
		t.Fatal("expected a warning")
	}
	if msg.Level != clioutput.LevelWarning {
		t.Fatalf("level = %v", msg.Level)
	}
	if !strings.Contains(msg.Details, "51.8 GiB") || !strings.Contains(msg.Details, "~22 GiB") {
		t.Fatalf("details = %q", msg.Details)
	}
	if !strings.Contains(msg.Details, "Resolved model repository size") {
		t.Fatalf("details = %q", msg.Details)
	}
	if !strings.Contains(msg.Details, "greater GPU capacity") || strings.Contains(msg.Details, "such as") {
		t.Fatalf("details = %q", msg.Details)
	}
	if strings.Contains(msg.Details, "tensor-parallel-size") {
		t.Fatalf("details = %q", msg.Details)
	}
}

func TestImageSoftSizingMessage_SkipsHardCapacity(t *testing.T) {
	img := imageWithStorage("g5.xlarge", storageBytes(51.8))
	if _, ok := ImageSoftSizingMessage(img); ok {
		t.Fatal("expected no soft sizing hint for hard capacity oversize")
	}
}

func TestImageSoftSizingMessage_SkipsMultiGPUGuidance(t *testing.T) {
	img := imageWithStorage("g5.12xlarge", storageBytes(51.8))
	if _, ok := ImageSoftSizingMessage(img); ok {
		t.Fatal("v0.1 must not recommend multi-GPU configuration")
	}
}

func TestInstanceSizingMessage_SkipsMultiGPUGuidance(t *testing.T) {
	img := imageWithStorage("g5.12xlarge", storageBytes(51.8))
	if _, ok := InstanceSizingMessage(img); ok {
		t.Fatal("v0.1 must not recommend multi-GPU configuration")
	}
}

func TestInstanceSizingMessage_ExceedsMultiGPUTotal(t *testing.T) {
	img := imageWithStorage("g5.12xlarge", storageBytes(96.3))
	msg, ok := InstanceSizingMessage(img)
	if !ok {
		t.Fatal("expected a warning")
	}
	if msg.Level != clioutput.LevelWarning {
		t.Fatalf("level = %v", msg.Level)
	}
	if !strings.Contains(msg.Details, "96.3 GiB") || !strings.Contains(msg.Details, "~88 GiB") {
		t.Fatalf("details = %q", msg.Details)
	}
	if !strings.Contains(msg.Details, "greater GPU capacity") || strings.Contains(msg.Details, "such as") {
		t.Fatalf("details = %q", msg.Details)
	}
	if strings.Contains(msg.Details, "4 GPUs") {
		t.Fatalf("details = %q", msg.Details)
	}
}

func TestInstanceSizingMessage_NoExampleWhenNothingIsLarger(t *testing.T) {
	img := imageWithStorage("p5.48xlarge", 700*gibibyte)
	msg, ok := InstanceSizingMessage(img)
	if !ok {
		t.Fatal("expected a warning")
	}
	if strings.Contains(msg.Details, "such as") {
		t.Fatalf("details = %q", msg.Details)
	}
	if !strings.Contains(msg.Details, "greater GPU capacity") {
		t.Fatalf("details = %q", msg.Details)
	}
}

func TestInstanceSizingMessage_RepositoryFallbackWording(t *testing.T) {
	img := imageWithStorage("g5.xlarge", storageBytes(51.8))
	msg, ok := InstanceSizingMessage(img)
	if !ok {
		t.Fatal("expected hint")
	}
	if !strings.Contains(msg.Details, "Resolved model repository size") {
		t.Fatalf("details = %q", msg.Details)
	}
	if strings.Contains(msg.Details, "Estimated model weight size") {
		t.Fatalf("details = %q", msg.Details)
	}
}

func TestServiceInstanceSizingMessage_SkipsMultiGPUGuidance(t *testing.T) {
	img := imageWithHFMetadata("g5.12xlarge", storageBytes(51.8), storageBytes(51.8))
	if _, ok := ServiceInstanceSizingMessage(img, img.Resolved.GPU, img.InstanceType); ok {
		t.Fatal("v0.1 must not recommend tensor parallelism")
	}
}

func TestServiceInstanceOversizeWarning_IncludesSuggestion(t *testing.T) {
	img := imageWithStorage("g5.xlarge", storageBytes(80))
	img.Resolved.Architecture = "x86_64"
	serviceGPU := &plan.ImageGPU{Model: "A10G", Count: 1, MemoryMiB: 22888, VCPU: 4}
	offerings := instancepolicy.Snapshot{
		Checked: true,
		Shapes: []instancepolicy.Offering{
			{Shape: ec2offer.GPUShape{Type: "g5.xlarge", GPUCount: 1, GPUMemoryMiB: 22888}, Architecture: "x86_64"},
			{Shape: ec2offer.GPUShape{Type: "g5.12xlarge", GPUCount: 4, GPUMemoryMiB: 22888}, Architecture: "x86_64"},
			{Shape: ec2offer.GPUShape{Type: "p4de.24xlarge", GPUCount: 1, GPUMemoryMiB: 98304}, Architecture: "x86_64"},
		},
	}
	msg, ok := ServiceInstanceOversizeWarning(img, serviceGPU, "g5.xlarge", offerings)
	if !ok || msg.Level != clioutput.LevelWarning {
		t.Fatalf("message = %+v, ok=%v", msg, ok)
	}
	if !strings.Contains(msg.Details, "g5.xlarge") || !strings.Contains(msg.Details, "p4de.24xlarge") {
		t.Fatalf("details = %q", msg.Details)
	}
	if _, ok := ServiceInstanceSizingMessage(img, serviceGPU, "g5.xlarge"); ok {
		t.Fatal("soft sizing should not repeat total oversize warning")
	}
}

func TestInstanceSizingMessage_WanLikeWeightFitsDespiteLargeRepository(t *testing.T) {
	const params = int64(1_418_996_800)
	img := imageWithHFMetadata("g5.xlarge", storageBytes(42.3), params*4)
	if _, ok := InstanceSizingMessage(img); ok {
		t.Fatal("expected no hint when estimated weight fits one GPU")
	}
}

func TestInstanceSizingMessage_UsesWeightWhenBothPresent(t *testing.T) {
	img := imageWithHFMetadata("g5.xlarge", storageBytes(51.8), storageBytes(51.8))
	msg, ok := InstanceSizingMessage(img)
	if !ok {
		t.Fatal("expected hint when weight exceeds GPU memory")
	}
	if !strings.Contains(msg.Details, "51.8 GiB") || !strings.Contains(msg.Details, "Estimated model weight size") {
		t.Fatalf("details = %q", msg.Details)
	}
}

func TestInstanceSizingMessage_WeightExceedsPerGPUMultiGPU(t *testing.T) {
	img := imageWithHFMetadata("g5.12xlarge", storageBytes(8), storageBytes(51.8))
	if _, ok := InstanceSizingMessage(img); ok {
		t.Fatal("v0.1 must not recommend multi-GPU configuration")
	}
}

func TestResolvedModelAdvisory_FallsBackToRepository(t *testing.T) {
	img := imageWithStorage("g5.xlarge", storageBytes(51.8))
	bytes, signal := ResolvedModelAdvisory(img)
	if signal != common.ModelAdvisorySignalRepository || bytes != storageBytes(51.8) {
		t.Fatalf("bytes=%d signal=%v", bytes, signal)
	}
}

func TestInstanceSizingMessage_UsesGPUSnapshot(t *testing.T) {
	img := imageWithStorage("g4dn.xlarge", 20*gibibyte)
	img.Resolved.GPU = &plan.ImageGPU{Model: "T4", Count: 1, MemoryMiB: 16384, VCPU: 4}
	msg, ok := InstanceSizingMessage(img)
	if !ok || !strings.Contains(msg.Details, "g4dn.xlarge") || !strings.Contains(msg.Details, "16") {
		t.Fatalf("msg = %#v ok=%v", msg, ok)
	}

	fits := imageWithStorage("g4dn.xlarge", 8*gibibyte)
	fits.Resolved.GPU = img.Resolved.GPU
	if _, ok := InstanceSizingMessage(fits); ok {
		t.Fatal("expected snapshot capacity to fit 8 GiB on one 16 GiB GPU")
	}

	if _, ok := InstanceSizingMessage(imageWithStorage("g4dn.xlarge", 20*gibibyte)); ok {
		t.Fatal("expected no hint without a snapshot or catalog entry")
	}
}

func TestInstanceSizingMessage_SkipsUnknownSizeOrInstance(t *testing.T) {
	if _, ok := InstanceSizingMessage(imageWithStorage("g5.xlarge", 0)); ok {
		t.Fatal("expected no hint without a model size")
	}
	if _, ok := InstanceSizingMessage(plan.Image{InstanceType: "g5.xlarge"}); ok {
		t.Fatal("expected no hint without resolved model storage")
	}
	if _, ok := InstanceSizingMessage(imageWithStorage("no.such.type", 80*gibibyte)); ok {
		t.Fatal("expected no hint for an unknown instance type")
	}
}

func storageBytes(gib float64) int64 {
	return int64(gib * float64(gibibyte))
}

func imageWithStorage(instanceType string, bytes int64) plan.Image {
	return imageWithHFMetadata(instanceType, bytes, 0)
}

func knownTestGPU(instanceType string) *plan.ImageGPU {
	switch instanceType {
	case "g5.xlarge":
		return &plan.ImageGPU{Model: "A10G", Count: 1, MemoryMiB: 22 * 1024, VCPU: 4}
	case "g5.12xlarge":
		return &plan.ImageGPU{Model: "A10G", Count: 4, MemoryMiB: 22 * 1024, VCPU: 48}
	case "p5.48xlarge":
		return &plan.ImageGPU{Model: "H100", Count: 8, MemoryMiB: 80 * 1024, VCPU: 192}
	default:
		return nil
	}
}

func imageWithHFMetadata(instanceType string, storageBytes, weightBytes int64) plan.Image {
	hf := &common.ModelSourceHuggingFace{UsedStorageBytes: storageBytes}
	if weightBytes > 0 {
		hf.EstimatedWeightBytes = weightBytes
	}
	return plan.Image{
		InstanceType: instanceType,
		Resolved: &plan.ImageResolution{
			GPU: knownTestGPU(instanceType),
			Model: plan.ImageModelSnapshot{
				Source: common.ModelSource{
					Type:        common.ModelSourceTypeHuggingFace,
					HuggingFace: hf,
				},
			},
		},
	}
}
