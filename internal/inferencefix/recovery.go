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

package inferencefix

import (
	"context"
	"crypto/sha256"
	"fmt"
	"maps"
	"time"

	"lvx-deploy/internal/catalog"
	"lvx-deploy/internal/clioutput"
	"lvx-deploy/internal/inferencepolicy"
	"lvx-deploy/internal/repository"
	"lvx-deploy/internal/types/common"
	"lvx-deploy/internal/types/plan"
	"lvx-deploy/internal/types/state"
	"lvx-deploy/internal/validation"
)

// Inputs captures what the worker actually started with, before the plan can
// be edited. Hardware and tuning are compared individually on the next attempt.
func Inputs(img plan.Image, attempt int) *state.ImageBuildInputs {
	r := img.Resolved
	if r == nil || r.Fingerprint == "" || attempt < 1 {
		return nil
	}
	target := catalog.BuildTarget(r.Model.Source, r.Runtime, img.InstanceType)
	if !validTarget(target) {
		return nil
	}
	target.InstanceType = ""
	identity := sha256.Sum256([]byte(fmt.Sprintf("%q/%q/%q/%t/%q", target, r.Architecture, r.Accelerator, r.TextOnly, r.ReasoningParser)))
	return &state.ImageBuildInputs{
		Identity:     fmt.Sprintf("%x", identity),
		Fingerprint:  r.Fingerprint,
		InstanceType: img.InstanceType,
		Attempt:      attempt,
		RuntimeArgs:  maps.Clone(img.Inference.RuntimeArgs),
	}
}

// FailedAttempt must run before requeue clears the worker error.
func FailedAttempt(si state.Image, task *common.StagingTask) *state.ImageBuildRecovery {
	if task == nil {
		return nil
	}
	old := si.Build.Inputs
	dest := task.Destination.AMI
	if old == nil || dest == nil || task.Status != common.StagingTaskStatusFailed || task.ImageID != si.ID || task.ModelID != si.ModelID ||
		task.ID == "" || si.Build.TaskID != task.ID || task.Attempt != old.Attempt || dest.Fingerprint != old.Fingerprint || dest.InstanceType != old.InstanceType {
		return nil
	}
	reason := inferencepolicy.BuildFailure(task.Error)
	if reason == inferencepolicy.UnsupportedArchitecture {
		return nil
	}
	if reason == "" {
		reason = unclassifiedStartupReason(task.Error)
	}
	if reason == "" {
		return nil
	}
	previous := *old
	previous.RuntimeArgs = maps.Clone(old.RuntimeArgs)
	return &state.ImageBuildRecovery{Failure: reason, Previous: previous}
}

func successfulRetry(img plan.Image, si state.Image) (previous, current state.ImageBuildInputs, ok bool) {
	b := si.Build
	if b.Recovery == nil || b.Inputs == nil || si.Status != state.ImageStatusReady || b.Status != common.StagingTaskStatusSucceeded ||
		b.Destination.AMIID == "" || b.Error != nil || img.OnDeploy == common.ActionDelete || si.HasPendingDeletion() ||
		!matchingAttempt(si, img) {
		return previous, current, false
	}
	old, now := b.Recovery.Previous, *b.Inputs
	return old, now, old.Attempt > 0 && old.Attempt == now.Attempt-1 && old.Identity == now.Identity
}

// singleChange compares consecutive attempts without interpreting engine values.
// An empty name denotes a hardware change. Removing an argument isn't a reusable fix.
func singleChange(old, now state.ImageBuildInputs) (name string, ok bool) {
	if old.Fingerprint == "" || validation.Inference(plan.ImageInference{RuntimeArgs: old.RuntimeArgs}) != nil {
		return "", false
	}
	if old.InstanceType != now.InstanceType {
		return "", maps.Equal(old.RuntimeArgs, now.RuntimeArgs)
	}
	for key := range old.RuntimeArgs {
		if _, exists := now.RuntimeArgs[key]; !exists {
			return "", false
		}
	}
	for key, value := range now.RuntimeArgs {
		if prev, exists := old.RuntimeArgs[key]; !exists || prev != value {
			if name != "" {
				return "", false
			}
			name = key
		}
	}
	return name, name != ""
}

func recovered(img plan.Image, si state.Image) (Fix, bool) {
	old, now, ok := successfulRetry(img, si)
	if !ok {
		return Fix{}, false
	}
	f := Fix{InferenceTarget: catalog.BuildTarget(img.Resolved.Model.Source, img.Resolved.Runtime, old.InstanceType), Failure: si.Build.Recovery.Failure, RecordedAt: time.Now().UTC()}
	name, ok := singleChange(old, now)
	if !ok {
		return Fix{}, false
	}
	if name == "" {
		f.Alternative = now.InstanceType
	} else {
		f.Inference.RuntimeArgs = common.RuntimeArgs{name: now.RuntimeArgs[name]}
	}
	return f, f.valid()
}

// Observe snapshots candidates before reconciliation mutates state in place.
// Its deferred callback reads only committed results, even on partial deploy
// failures. A previously ready image cannot recreate a removed entry.
func Observe(ctx context.Context, repo repository.Repository, before []state.Image, interactive bool) func() {
	return observe(ctx, repo, before, interactive, CanPrompt)
}

func observe(ctx context.Context, repo repository.Repository, before []state.Image, interactive bool, canPrompt func() bool) func() {
	pending := map[string]bool{}
	for _, si := range before {
		if si.Status != state.ImageStatusReady && si.Build.Inputs != nil {
			pending[si.ID] = true
		}
	}
	return func() {
		if len(pending) == 0 {
			return
		}
		observed, desired, err := repo.ReadBothProjects()
		if err != nil && !repo.StateExists() {
			return
		}
		if err != nil {
			clioutput.WarnNotice(ctx, "Could not check image recoveries in the saved project. The local catalog was left unchanged.")
			return
		}
		if observed.ID != desired.ID {
			return
		}
		images := make(map[string]plan.Image, len(desired.Images))
		for _, img := range desired.Images {
			images[img.ID] = img
		}
		offered := false
		for _, si := range observed.Images {
			if !pending[si.ID] || si.Build.Recovery == nil {
				continue
			}
			img, ok := images[si.ID]
			if !ok {
				continue
			}
			f, ok := recovered(img, si)
			if !ok {
				continue
			}
			changed, err := save(f)
			if err != nil {
				clioutput.WarnNotice(ctx, "Could not save the image build fix in ~/.lvx-deploy/inference-configs.yaml. %v", err)
				continue
			}
			if !changed {
				continue
			}
			flag, _ := f.setting()
			clioutput.InfoNotice(ctx, "Image %s recovered after %s. Saved the change to %s in the local catalog. Review with lvx ic show %s or preview a draft with lvx ic contribute %s.", si.ID, f.symptom(), flag, f.ID(), f.ID())
			if !offered && interactive && ctx.Err() == nil && canPrompt() {
				offered = true
				if clioutput.FromContext(ctx).Confirm("Show a draft for contributing this fix to the Community catalog? Nothing will be sent.") {
					_ = Preview(ctx, f)
				}
			}
		}
	}
}
