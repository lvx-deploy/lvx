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

package plan

import (
	"time"

	"lvx-deploy/internal/types/common"
)

// ImageAcceleratorNVIDIA is the only accelerator class written for image builds today.
const ImageAcceleratorNVIDIA = "nvidia"

// Image declares a pre-built launch bundle (model + runtime + CPU architecture).
// InstanceType is the ephemeral build worker instance type, not the service fleet size.
type Image struct {
	Component `yaml:",inline" json:",inline"`

	ModelID      string           `json:"model_id" yaml:"model_id"`
	InstanceType string           `json:"instance_type" yaml:"instance_type"`
	Inference    ImageInference   `json:"inference,omitempty" yaml:"inference,omitempty"`
	Resolved     *ImageResolution `json:"resolved,omitempty" yaml:"resolved,omitempty"`
}

// ImageInference records the runtime arguments selected for this image.
type ImageInference struct {
	RuntimeArgs common.RuntimeArgs `json:"runtime_args,omitempty" yaml:"runtime_args,omitempty"`
}

// ImageGPU is the NVIDIA hardware snapshot captured when the instance type was chosen.
// MemoryMiB is the memory of one GPU.
type ImageGPU struct {
	InstanceType string `json:"instance_type,omitempty" yaml:"instance_type,omitempty"`
	Model        string `json:"model,omitempty" yaml:"model,omitempty"`
	Count        int    `json:"count,omitempty" yaml:"count,omitempty"`
	MemoryMiB    int    `json:"memory_mib,omitempty" yaml:"memory_mib,omitempty"`
	VCPU         int    `json:"vcpu,omitempty" yaml:"vcpu,omitempty"`
}

// ImageResolution holds a snapshot of the composed bundle at resolve time.
type ImageResolution struct {
	Model           ImageModelSnapshot   `json:"model" yaml:"model"`
	Runtime         ImageRuntimeSnapshot `json:"runtime" yaml:"runtime"`
	Inference       ImageInference       `json:"inference,omitempty" yaml:"inference,omitempty"`
	TextOnly        bool                 `json:"text_only,omitempty" yaml:"text_only,omitempty"`
	ReasoningParser string               `json:"reasoning_parser,omitempty" yaml:"reasoning_parser,omitempty"`

	GPU          *ImageGPU `json:"gpu,omitempty" yaml:"gpu,omitempty"`
	Architecture string    `json:"architecture,omitempty" yaml:"architecture,omitempty"`
	Accelerator  string    `json:"accelerator,omitempty" yaml:"accelerator,omitempty"`
	BundleName   string    `json:"bundle_name" yaml:"bundle_name"`
	Fingerprint  string    `json:"fingerprint" yaml:"fingerprint"`
}

// ImageModelSnapshot captures display-relevant model metadata for a image.
type ImageModelSnapshot struct {
	Source common.ModelSource `json:"source" yaml:"source"`
	Ref    string             `json:"ref" yaml:"ref"`
}

// ImageRuntimeSnapshot captures digest-pinned runtime metadata for an image.
type ImageRuntimeSnapshot struct {
	Type             RuntimeType `json:"type" yaml:"type"`
	Tag              string      `json:"tag" yaml:"tag"`
	Digest           string      `json:"digest" yaml:"digest"`
	UpstreamImageRef string      `json:"upstream_image_ref" yaml:"upstream_image_ref"`
	FullSizeBytes    int64       `json:"full_size_bytes" yaml:"full_size_bytes"`
	ResolvedAt       time.Time   `json:"resolved_at" yaml:"resolved_at"`
}
