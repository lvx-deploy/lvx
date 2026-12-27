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

package deploy

import (
	"fmt"

	"lvx-deploy/internal/types/plan"
	"lvx-deploy/internal/types/state"
)

type imageBuildWatchOutcome string

const (
	imageBuildWatchNoop            imageBuildWatchOutcome = "noop"
	imageBuildWatchSucceeded       imageBuildWatchOutcome = "succeeded"
	imageBuildWatchPartiallyFailed imageBuildWatchOutcome = "partially_failed"
	imageBuildWatchFailed          imageBuildWatchOutcome = "failed"
	imageBuildWatchDetached        imageBuildWatchOutcome = "detached"
	imageBuildWatchInterrupted     imageBuildWatchOutcome = "interrupted"
)

// imageBuildWatchResult keeps terminal build failures distinct from a user
// detach or command interruption. Later deploy phases can decide how each
// outcome affects persistence and the command exit status without re-reading
// renderer state.
type imageBuildWatchResult struct {
	Outcome   imageBuildWatchOutcome
	Succeeded int
	Failed    int
	Pending   int
}

// ImageBuildFailureError reports a terminal image-build outcome after the
// reconciled image state has been persisted. Callers can use errors.As to
// distinguish this expected deploy failure from infrastructure or I/O errors.
type ImageBuildFailureError struct {
	Succeeded int
	Failed    int
}

// Error implements error.
func (e *ImageBuildFailureError) Error() string {
	if e == nil {
		return "image build failed"
	}
	total := e.Succeeded + e.Failed
	if e.Succeeded > 0 {
		return fmt.Sprintf("%d of %d image builds failed", e.Failed, total)
	}
	if e.Failed == 1 {
		return "image build failed"
	}
	return fmt.Sprintf("%d image builds failed", e.Failed)
}

func (r imageBuildWatchResult) hasFailures() bool {
	return r.Failed > 0
}

// persistImageBuildWatchResult saves the reconciled terminal state before
// turning a failed watch outcome into the deploy-stopping typed error.
func (o *Orchestrator) persistImageBuildWatchResult(result imageBuildWatchResult) error {
	if result.hasFailures() && o.renderer != nil {
		o.renderer.EndFailedDeployment()
	}
	if err := o.saveProjects(); err != nil {
		return fmt.Errorf("failed to persist image build state: %w", err)
	}
	if result.hasFailures() {
		return &ImageBuildFailureError{
			Succeeded: result.Succeeded,
			Failed:    result.Failed,
		}
	}
	return nil
}

func imageBuildWatchObservation(stateImages []state.Image, planImages []plan.Image) imageBuildWatchResult {
	result := imageBuildWatchResult{Outcome: imageBuildWatchNoop}
	if len(planImages) == 0 {
		return result
	}

	stateByID := make(map[string]state.Image, len(stateImages))
	for _, image := range stateImages {
		stateByID[image.ID] = image
	}
	for _, image := range planImages {
		observed, ok := stateByID[image.ID]
		if !ok {
			result.Pending++
			continue
		}
		switch observed.Status {
		case state.ImageStatusReady:
			result.Succeeded++
		case state.ImageStatusError:
			result.Failed++
		default:
			result.Pending++
		}
	}
	return result
}

func imageBuildWatchTerminalResult(stateImages []state.Image, planImages []plan.Image) (imageBuildWatchResult, bool) {
	result := imageBuildWatchObservation(stateImages, planImages)
	if result.Pending > 0 {
		return result, false
	}

	switch {
	case result.Failed > 0 && result.Succeeded > 0:
		result.Outcome = imageBuildWatchPartiallyFailed
	case result.Failed > 0:
		result.Outcome = imageBuildWatchFailed
	case result.Succeeded > 0:
		result.Outcome = imageBuildWatchSucceeded
	default:
		result.Outcome = imageBuildWatchNoop
	}
	return result, true
}

func imageBuildWatchNonterminalResult(
	stateImages []state.Image,
	planImages []plan.Image,
	outcome imageBuildWatchOutcome,
) imageBuildWatchResult {
	result := imageBuildWatchObservation(stateImages, planImages)
	result.Outcome = outcome
	return result
}
