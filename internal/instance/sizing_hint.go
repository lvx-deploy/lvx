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
	"fmt"
	"strconv"
	"strings"

	"lvx-deploy/internal/clioutput"
	"lvx-deploy/internal/flags"
	"lvx-deploy/internal/instancepolicy"
	"lvx-deploy/internal/types/common"
	"lvx-deploy/internal/types/plan"
)

// InstanceSizingMessage returns the v0.1 GPU sizing advisory for tests and catalog callers.
func InstanceSizingMessage(img plan.Image) (clioutput.Message, bool) {
	return imageHardCapacityMessage(img)
}

// ImageSoftSizingMessage remains as the image add/edit and build-watch hook.
// v0.1 has no soft multi-GPU sizing guidance.
func ImageSoftSizingMessage(_ plan.Image) (clioutput.Message, bool) {
	return clioutput.Message{}, false
}

// ImageHardCapacityConfirmSection returns plain warning copy when resolved model size exceeds
// total GPU memory on the image instance type, optionally with a regional fit suggestion.
func ImageHardCapacityConfirmSection(img plan.Image, offerings instancepolicy.Snapshot, instanceTypeFlag string) (string, bool) {
	msg, ok := imageHardCapacityMessage(img)
	if !ok {
		return "", false
	}
	section := clioutput.PlainMultilineDetails(msg.Details)
	if suggestion := fitSuggestionForImage(img, offerings, instanceTypeFlag); suggestion != "" {
		section += "\n\n" + suggestion
	}
	return section, true
}

func fitSuggestionForImage(img plan.Image, offerings instancepolicy.Snapshot, instanceTypeFlag string) string {
	if img.Resolved == nil || img.Resolved.GPU == nil {
		return ""
	}
	size, signal := ResolvedModelAdvisory(img)
	return FitSuggestion(FitInput{
		Size:              size,
		Signal:            signal,
		InstanceType:      img.InstanceType,
		GPUCount:          img.Resolved.GPU.Count,
		GPUMemoryMiB:      img.Resolved.GPU.MemoryMiB,
		ImageArchitecture: img.Resolved.Architecture,
		Offerings:         offerings,
		InstanceTypeFlag:  instanceTypeFlag,
	})
}

func imageHardCapacityMessage(img plan.Image) (clioutput.Message, bool) {
	size, signal := ResolvedModelAdvisory(img)
	if size <= 0 {
		return clioutput.Message{}, false
	}
	gpu, ok := imageGPUCapacity(img)
	if !ok {
		return clioutput.Message{}, false
	}
	total := int64(gpu.MemoryGiBTotal) * gibibyte
	if size <= total {
		return clioutput.Message{}, false
	}
	return capacityMessage(img.InstanceType, size, gpu.MemoryGiBTotal, signal), true
}

// ServiceInstanceSizingMessage remains as the service add/edit advisory hook.
// v0.1 has no soft multi-GPU sizing guidance.
func ServiceInstanceSizingMessage(_ plan.Image, _ *plan.ImageGPU, _ string) (clioutput.Message, bool) {
	return clioutput.Message{}, false
}

// ServiceInstanceOversizeWarning returns a non-blocking warning when the advisory exceeds service fleet GPU memory.
func ServiceInstanceOversizeWarning(img plan.Image, gpu *plan.ImageGPU, instanceType string, offerings instancepolicy.Snapshot) (clioutput.Message, bool) {
	size, signal := ResolvedModelAdvisory(img)
	if size <= 0 {
		return clioutput.Message{}, false
	}
	cap, ok := planGPUCapacity(gpu)
	if !ok || strings.TrimSpace(instanceType) == "" {
		return clioutput.Message{}, false
	}
	total := int64(cap.MemoryGiBTotal) * gibibyte
	if size <= total {
		return clioutput.Message{}, false
	}
	suggestion := FitSuggestion(FitInput{
		Size:              size,
		Signal:            signal,
		InstanceType:      instanceType,
		GPUCount:          cap.Count,
		GPUMemoryMiB:      gpu.MemoryMiB,
		ImageArchitecture: imageArchitecture(img),
		Offerings:         offerings,
		InstanceTypeFlag:  serviceInstanceTypeFlag,
	})
	return serviceOversizeWarningMessage(size, cap.MemoryGiBTotal, instanceType, signal, suggestion), true
}

func imageArchitecture(img plan.Image) string {
	if img.Resolved == nil {
		return ""
	}
	return strings.TrimSpace(img.Resolved.Architecture)
}

func serviceOversizeWarningMessage(size int64, totalGiB int, instanceType string, signal common.ModelAdvisorySignal, suggestion string) clioutput.Message {
	sizeLabel := formatModelGiB(size)
	totalLabel := strconv.Itoa(totalGiB)
	id := clioutput.WarnServiceInstanceOversizeNoExample
	if signal == common.ModelAdvisorySignalRepository {
		id = clioutput.WarnServiceInstanceRepositoryOversizeNoExample
	}
	msg := clioutput.DefaultMessageRegistry.Get(id, sizeLabel, totalLabel, instanceType)
	if strings.TrimSpace(suggestion) != "" {
		msg.Details = msg.Details + "\n\n" + suggestion
	}
	return msg
}

const serviceInstanceTypeFlag = flags.ServiceInstanceType

// ImageGPUCount returns the GPU count stored on the image resolution.
func ImageGPUCount(img plan.Image) (int, bool) {
	gpu, ok := imageGPUCapacity(img)
	if !ok || gpu.Count < 1 {
		return 0, false
	}
	return gpu.Count, true
}

type gpuCapacity struct {
	Count          int
	MemoryGiBEach  int
	MemoryGiBTotal int
}

func imageGPUCapacity(img plan.Image) (gpuCapacity, bool) {
	if img.Resolved == nil || img.Resolved.GPU == nil {
		return gpuCapacity{}, false
	}
	return planGPUCapacity(img.Resolved.GPU)
}

func planGPUCapacity(gpu *plan.ImageGPU) (gpuCapacity, bool) {
	if gpu == nil || gpu.Count < 1 || gpu.MemoryMiB < 1 {
		return gpuCapacity{}, false
	}
	each := mibToGiB(gpu.MemoryMiB)
	if each < 1 {
		each = 1
	}
	return gpuCapacity{
		Count:          gpu.Count,
		MemoryGiBEach:  each,
		MemoryGiBTotal: each * gpu.Count,
	}, true
}

func mibToGiB(mib int) int {
	if mib <= 0 {
		return 0
	}
	return (mib + 512) / 1024
}

func capacityMessage(instanceType string, size int64, totalGiB int, signal common.ModelAdvisorySignal) clioutput.Message {
	sizeLabel := formatModelGiB(size)
	totalLabel := strconv.Itoa(totalGiB)
	id := clioutput.WarnImageInstanceWeightCapacityNoExample
	if signal == common.ModelAdvisorySignalRepository {
		id = clioutput.WarnImageInstanceRepositoryCapacityNoExample
	}
	return clioutput.DefaultMessageRegistry.Get(id, sizeLabel, totalLabel, instanceType)
}

func formatModelGiB(bytes int64) string {
	return fmt.Sprintf("%.1f GiB", float64(bytes)/float64(gibibyte))
}

const gibibyte = 1024 * 1024 * 1024
