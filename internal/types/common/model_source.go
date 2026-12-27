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

package common

// ModelSourceType identifies where a model artifact originates.
type ModelSourceType string

const (
	ModelSourceTypeHuggingFace ModelSourceType = "hugging_face"
)

// ModelSource describes a model's upstream origin.
type ModelSource struct {
	Type ModelSourceType `json:"type" yaml:"type"`

	HuggingFace *ModelSourceHuggingFace `json:"hugging_face,omitempty" yaml:"hugging_face,omitempty"`
}

// ModelSourceHuggingFace holds Hugging Face repository metadata.
type ModelSourceHuggingFace struct {
	RepoID                       string           `json:"repo_id" yaml:"repo_id"`
	Revision                     string           `json:"revision" yaml:"revision"`
	UsedStorageBytes             int64            `json:"used_storage_bytes,omitempty" yaml:"used_storage_bytes,omitempty"`
	SafetensorsParameterTotal    int64            `json:"safetensors_parameter_total,omitempty" yaml:"safetensors_parameter_total,omitempty"`
	SafetensorsParametersByDtype map[string]int64 `json:"safetensors_parameters_by_dtype,omitempty" yaml:"safetensors_parameters_by_dtype,omitempty"`
	EstimatedWeightBytes         int64            `json:"estimated_weight_bytes,omitempty" yaml:"estimated_weight_bytes,omitempty"` // EstimatedWeightBytes is serialized safetensors tensor weight size, not GPU memory usage
	PipelineTag                  string           `json:"pipeline_tag,omitempty" yaml:"pipeline_tag,omitempty"`
	LibraryName                  string           `json:"library_name,omitempty" yaml:"library_name,omitempty"`
	Config                       *HFModelConfig   `json:"config,omitempty" yaml:"config,omitempty"`
}

// HFModelConfig contains only model facts read from config.json at the pinned revision.
// A zero context limit means that the limit could not be determined safely.
type HFModelConfig struct {
	Architectures []string `json:"architectures,omitempty" yaml:"architectures,omitempty"`
	ModelType     string   `json:"model_type,omitempty" yaml:"model_type,omitempty"`
	TextModelType string   `json:"text_model_type,omitempty" yaml:"text_model_type,omitempty"`
	MaxModelLen   int      `json:"max_model_len,omitempty" yaml:"max_model_len,omitempty"`
}

// HFRepoID returns the Hugging Face repo ID when source type is hugging_face.
func (s ModelSource) HFRepoID() string {
	if s.HuggingFace == nil {
		return ""
	}
	return s.HuggingFace.RepoID
}

// HFRevision returns the resolved Hugging Face commit SHA when source type is hugging_face.
func (s ModelSource) HFRevision() string {
	if s.HuggingFace == nil {
		return ""
	}
	return s.HuggingFace.Revision
}

// HFUsedStorageBytes returns Hugging Face reported storage usage when source type is hugging_face.
func (s ModelSource) HFUsedStorageBytes() int64 {
	if s.HuggingFace == nil {
		return 0
	}
	return s.HuggingFace.UsedStorageBytes
}

// HFEstimatedWeightBytes returns estimated serialized tensor weight size when resolved from safetensors metadata.
func (s ModelSource) HFEstimatedWeightBytes() int64 {
	if s.HuggingFace == nil {
		return 0
	}
	return s.HuggingFace.EstimatedWeightBytes
}

// BuildContentKey returns the resolved artifact identity used for image build dedup.
func (s ModelSource) BuildContentKey() string {
	switch s.Type {
	case ModelSourceTypeHuggingFace:
		return s.HFRevision()
	default:
		return ""
	}
}
