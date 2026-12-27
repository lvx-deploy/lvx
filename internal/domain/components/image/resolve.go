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

package image

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"maps"
	"strings"

	"lvx-deploy/internal/catalog"
	"lvx-deploy/internal/types/plan"
	"lvx-deploy/internal/validation"
)

func resolveImage(model plan.Model, runtime plan.RuntimeResolution, instanceType, architecture, accelerator string) (*plan.ImageResolution, error) {
	if model.Resolved == nil {
		return nil, fmt.Errorf("model %q has no resolved metadata", model.ID)
	}
	if strings.TrimSpace(instanceType) == "" {
		return nil, fmt.Errorf("instance type is required")
	}
	architecture = strings.TrimSpace(architecture)
	if architecture == "" {
		return nil, fmt.Errorf("CPU architecture is required")
	}
	accelerator = strings.TrimSpace(accelerator)
	if accelerator == "" {
		return nil, fmt.Errorf("accelerator is required")
	}
	if model.Resolved.Source.BuildContentKey() == "" {
		return nil, fmt.Errorf("model %q has no resolved build content key", model.ID)
	}
	if strings.TrimSpace(runtime.Digest) == "" {
		return nil, fmt.Errorf("runtime has no resolved digest")
	}

	rule := catalog.Inference(model.Resolved.Source, string(runtime.Runtime), runtime.Tag)
	return &plan.ImageResolution{
		Model: plan.ImageModelSnapshot{
			Source: model.Resolved.Source,
			Ref:    model.Ref,
		},
		Runtime:         runtimeSnapshotFromResolution(runtime),
		TextOnly:        rule.TextOnly,
		ReasoningParser: rule.ReasoningParser,
		Architecture:    architecture,
		Accelerator:     accelerator,
		BundleName:      buildBundleName(model, runtime, architecture),
		Fingerprint:     buildFingerprint(model, runtime, architecture),
	}, nil
}

func runtimeSnapshotFromResolution(runtime plan.RuntimeResolution) plan.ImageRuntimeSnapshot {
	return plan.ImageRuntimeSnapshot{
		Type:             runtime.Runtime,
		Tag:              runtime.Tag,
		Digest:           runtime.Digest,
		UpstreamImageRef: runtime.UpstreamImageRef,
		FullSizeBytes:    runtime.FullSizeBytes,
		ResolvedAt:       runtime.ResolvedAt,
	}
}

func runtimeResolutionFromSnapshot(snapshot plan.ImageRuntimeSnapshot) plan.RuntimeResolution {
	return plan.RuntimeResolution{
		Runtime:          snapshot.Type,
		Tag:              snapshot.Tag,
		Digest:           snapshot.Digest,
		UpstreamImageRef: snapshot.UpstreamImageRef,
		FullSizeBytes:    snapshot.FullSizeBytes,
		ResolvedAt:       snapshot.ResolvedAt,
	}
}

// buildBundleName returns a readable bake identity for humans and plan/state display.
// Format: {model_ref}/{runtime}@{tag}/{architecture}
// Example: TinyLlama/TinyLlama-1.1B-Chat-v1.0/vllm@v0.25.0/x86_64
func buildBundleName(model plan.Model, runtime plan.RuntimeResolution, architecture string) string {
	modelPart := strings.TrimSpace(model.Ref)
	if modelPart == "" {
		modelPart = "model"
	}
	runtimePart := string(runtime.Runtime)
	if runtime.Tag != "" {
		runtimePart = runtimePart + "@" + runtime.Tag
	}
	return fmt.Sprintf("%s/%s/%s", modelPart, runtimePart, architecture)
}

// buildFingerprint hashes resolved build inputs for AMI dedup and skip-rebuild checks.
// It uses artifact identity (model content key, runtime digest, CPU architecture), not component IDs.
func buildFingerprint(model plan.Model, runtime plan.RuntimeResolution, architecture string) string {
	parts := []string{
		model.Resolved.Source.BuildContentKey(),
		runtime.Digest,
		architecture,
	}
	sum := sha256.Sum256([]byte(strings.Join(parts, "|")))
	return "sha256:" + hex.EncodeToString(sum[:])
}

func fingerprintWithInference(base string, inference plan.ImageInference) string {
	if len(inference.RuntimeArgs) == 0 {
		return base
	}
	encoded, _ := json.Marshal(inference.RuntimeArgs.Argv())
	sum := sha256.Sum256([]byte(base + "|runtime_args=" + string(encoded)))
	return "sha256:" + hex.EncodeToString(sum[:])
}

func fingerprintWithServing(base string, inference plan.ImageInference, textOnly bool, parser string) string {
	base = fingerprintWithInference(base, inference)
	if !textOnly && parser == "" {
		return base
	}
	sum := sha256.Sum256([]byte(fmt.Sprintf("%s|text_only=%t|reasoning_parser=%s", base, textOnly, parser)))
	return "sha256:" + hex.EncodeToString(sum[:])
}

// applyInference runs once on a newly resolved base fingerprint. Saved fixes
// are copied into the image so subsequent catalog edits cannot change retries.
func applyInference(res *plan.ImageResolution, settings plan.ImageInference) error {
	if err := validation.Inference(settings); err != nil {
		return err
	}
	res.Inference = plan.ImageInference{RuntimeArgs: maps.Clone(settings.RuntimeArgs)}
	res.Fingerprint = fingerprintWithServing(res.Fingerprint, settings, res.TextOnly, res.ReasoningParser)
	return nil
}
