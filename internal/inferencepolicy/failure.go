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
	"regexp"
	"strconv"
	"strings"

	"lvx-deploy/internal/types/common"
)

const (
	MambaCache              = "mamba_cache"
	KVCache                 = "kv_cache"
	CUDAMemory              = "cuda_oom"
	GPUReservation          = "gpu_reservation"
	HostMemory              = "container_oom"
	UnsupportedArchitecture = "unsupported_architecture"
)

// BuildFailure returns a bounded category. Never persist raw worker diagnostics
// in the inference catalog or interpolate them into suggested commands.
func BuildFailure(e *common.StagingError) string {
	if e == nil {
		return ""
	}
	for _, line := range append([]string{e.Message, e.Summary}, e.Diagnostics...) {
		text := strings.ReplaceAll(strings.ToLower(line), "kv-cache", "kv cache")
		has := func(s string) bool { return strings.Contains(text, s) }
		switch {
		case has("cuda out of memory") || has("cuda error: out of memory"):
			return CUDAMemory
		case has("free memory") && has("less than desired gpu memory utilization"):
			return GPUReservation
		case has("mamba") && has("cache") && (has("insufficient") || has("not enough") || has("exceed") ||
			has("smaller than") || has("less than") || has("too small") || has("at least") || has("cannot allocate") ||
			has("max_num_seqs") && (has("greater than") || has("while only") && has("blocks were available"))):
			return MambaCache
		case has("no available memory for the cache blocks") || has("kv cache") && (has("larger than") ||
			has("not enough") || has("insufficient") || has("exceeds") || has("needed") && has("available") ||
			has("failed to allocate kv cache blocks") || has("could not allocate cache blocks") || has("cannot allocate kv cache blocks")):
			return KVCache
		case has("unsupported model architecture") || has("model architectures") && has("not supported"):
			return UnsupportedArchitecture
		}
	}
	if e.Code == "image_build.container_oom" || e.Container != nil && e.Container.OOMKilled != nil && *e.Container.OOMKilled {
		return HostMemory
	}
	return ""
}

// vLLM reports both counts on the same line when graph capture fails.
// Only use a complete numeric pair. Other diagnostics may contain unrelated
// numbers, including suggested limits and memory sizes.
var mambaCounts = regexp.MustCompile(`(?i)\bmax_num_seqs \(([1-9][0-9]{0,8})\) exceeds available Mamba cache blocks \(([1-9][0-9]{0,8})\)`)

// MambaLimits keeps the displayed counts and retry suggestion tied to the
// same diagnostic. Without a valid pair we can only halve an explicit limit.
func MambaLimits(e *common.StagingError, configured int) (requested, available, suggested int) {
	if e == nil {
		return 0, 0, 0
	}
	for _, line := range append([]string{e.Message, e.Summary}, e.Diagnostics...) {
		counts := mambaCounts.FindStringSubmatch(line)
		if counts == nil {
			continue
		}
		requested, _ = strconv.Atoi(counts[1])
		available, _ = strconv.Atoi(counts[2])
		if requested <= available || configured != 0 && configured != requested {
			continue
		}
		return requested, available, min(requested/2, available)
	}
	return 0, 0, configured / 2
}
