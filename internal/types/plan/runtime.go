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

import "time"

type RuntimeType string

const (
	RuntimeTypeVLLM RuntimeType = "vllm"
)

type RuntimeResolution struct {
	Runtime          RuntimeType `json:"type" yaml:"type"`
	Tag              string      `json:"tag" yaml:"tag"`
	UpstreamImageRef string      `json:"upstream_image_ref" yaml:"upstream_image_ref"`
	Digest           string      `json:"digest" yaml:"digest"`
	FullSizeBytes    int64       `json:"full_size_bytes" yaml:"full_size_bytes"`
	ResolvedAt       time.Time   `json:"resolved_at" yaml:"resolved_at"`
}
