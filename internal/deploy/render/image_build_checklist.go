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

package render

import (
	"fmt"
	"strings"

	"lvx-deploy/internal/types/common"
)

// imageBuildChecklistTotal matches IMAGE_BUILD_STEP_COUNT in image_build_worker.py.
const imageBuildChecklistTotal = 12

// Step indices match image_build_worker.py (stable checklist).
const (
	imageBuildStepRuntime        = 2
	imageBuildStepHFDownload     = 3
	imageBuildStepSyncModel      = 4
	imageBuildStepHFInstall      = 5
	imageBuildStepStageUpload    = 6
	imageBuildStepStartContainer = 7
)

// imageBuildChecklistMessages are default milestone bodies for steps 1..12 when the
// CLI catches up after a poll gap (S3 task JSON only stores latest progress).
var imageBuildChecklistMessages = map[int]string{
	1:  "Booting image build worker",
	2:  "Pulling runtime image",
	3:  "Downloading model from Hugging Face",
	4:  "Copying staged model onto build worker for bake",
	5:  "Installing model artifacts for container",
	6:  "Persisting model to project storage",
	7:  "Starting inference container",
	8:  "Waiting for health check",
	9:  "Preparing container for launch image",
	10: "Installing lvx-auth sidecar",
	11: "Registering launch image from instance snapshot",
	12: "Wait for disk snapshot and launch image to become available",
}

func isImageBuildChecklistProgress(p common.StagingProgress) bool {
	return p.Steps == imageBuildChecklistTotal && p.Step > 0
}

func imageBuildChecklistMessage(step int) (string, bool) {
	msg, ok := imageBuildChecklistMessages[step]
	return msg, ok
}

// imageBuildChecklistGapFill returns a catch-up line for a missed step index.
// acquisition is s3_cached or hugging_face from the build task (see state.ImageDestination).
func imageBuildChecklistGapFill(step int, acquisition string) (string, bool) {
	return imageBuildChecklistGapFillForCatchUp(step, acquisition, "")
}

func imageBuildChecklistGapFillForCatchUp(step int, acquisition, workerInstanceID string) (string, bool) {
	if step == 1 && strings.TrimSpace(workerInstanceID) != "" {
		return fmt.Sprintf("Booting image build worker (%s)", strings.TrimSpace(workerInstanceID)), true
	}
	if msg, ok := imageBuildGapFillNotNeeded(step, acquisition); ok {
		return msg, true
	}
	return imageBuildChecklistMessage(step)
}

func imageBuildGapFillNotNeeded(step int, acquisition string) (string, bool) {
	switch acquisition {
	case common.ImageModelAcquisitionS3Cached:
		switch step {
		case imageBuildStepHFDownload:
			return "Downloading model from Hugging Face - skipped (already staged)", true
		case imageBuildStepHFInstall:
			return "Installing model artifacts for container - skipped (already on build worker from project storage copy)", true
		case imageBuildStepStageUpload:
			return "Persisting model to project storage - skipped (already staged)", true
		}
	case common.ImageModelAcquisitionHuggingFace:
		switch step {
		case imageBuildStepSyncModel:
			return "Copying staged model onto build worker for bake - skipped (loaded from Hugging Face download)", true
		}
	}
	return "", false
}

func formatImageBuildWorkerBootLine(instanceID string) string {
	instanceID = strings.TrimSpace(instanceID)
	return fmt.Sprintf("%d/%d Booting image build worker (%s)", 1, imageBuildChecklistTotal, instanceID)
}
