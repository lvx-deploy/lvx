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

package statejournal

import "lvx-deploy/internal/types/state"

var componentStatusesBlockingCompaction = map[string]struct{}{
	"BUILDING":  {},
	"DEPLOYING": {},
	"DELETING":  {},
	"ERROR":     {},
	"SCALING":   {},
	"STAGING":   {},
	"STOPPING":  {},
	"UPDATING":  {},
	"CREATING":  {},
	"WAITING":   {},
}

// IsCompact reports whether j already holds the post-success compact form.
func IsCompact(j *state.AWSDeployJournal) bool {
	if j == nil {
		return false
	}
	if j.Status != state.StatusSuccess {
		return false
	}
	if len(j.Steps) > 0 || len(j.StepOrder) > 0 {
		return false
	}
	return j.CurrentStep == "" && j.CurrentStepOp == "" &&
		j.Attempt == 0 && j.StartedAt == "" && j.UpdatedAt == "" && j.Error == ""
}

// ShouldCompact reports whether j is eligible to drop step history while
// retaining resource handles. Pass componentStatus as "" to skip the gate.
func ShouldCompact(j *state.AWSDeployJournal, componentStatus string) bool {
	if j == nil || IsCompact(j) {
		return false
	}
	if j.Status != state.StatusSuccess {
		return false
	}
	if componentStatus != "" {
		if _, blocked := componentStatusesBlockingCompaction[componentStatus]; blocked {
			return false
		}
	}
	return len(j.Steps) > 0 || len(j.StepOrder) > 0 ||
		j.CurrentStep != "" || j.CurrentStepOp != "" ||
		j.Attempt > 0 || j.StartedAt != "" || j.UpdatedAt != "" || j.Error != ""
}

// Compact returns the compact post-success form of j. Returns nil when a
// successful delete journal has no remaining resources.
func Compact(j *state.AWSDeployJournal) *state.AWSDeployJournal {
	if j == nil {
		return nil
	}
	if j.Status != state.StatusSuccess {
		return j
	}

	resources := copyResources(j.Resources)
	if len(resources) == 0 && j.Operation == state.OperationDelete {
		return nil
	}

	version := j.Version
	if version == 0 {
		version = 1
	}

	return &state.AWSDeployJournal{
		Version:     version,
		Operation:   j.Operation,
		Status:      state.StatusSuccess,
		CompletedAt: j.CompletedAt,
		Resources:   resources,
	}
}

func copyResources(resources map[string]state.AWSDeployResource) map[string]state.AWSDeployResource {
	if len(resources) == 0 {
		return nil
	}
	out := make(map[string]state.AWSDeployResource, len(resources))
	for key, resource := range resources {
		out[key] = resource
	}
	return out
}

func compactIfEligible(j *state.AWSDeployJournal, componentStatus string) *state.AWSDeployJournal {
	if !ShouldCompact(j, componentStatus) {
		return j
	}
	return Compact(j)
}
