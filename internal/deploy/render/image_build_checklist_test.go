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
	"strings"
	"testing"

	"lvx-deploy/internal/types/common"
)

func TestImageBuildChecklistGapFill_S3Cached(t *testing.T) {
	msg, ok := imageBuildChecklistGapFill(imageBuildStepHFDownload, common.ImageModelAcquisitionS3Cached)
	if !ok || !strings.Contains(msg, "skipped") || !strings.Contains(msg, "already staged") {
		t.Fatalf("step 3 gap fill: %q ok=%v", msg, ok)
	}
	msg, ok = imageBuildChecklistGapFill(imageBuildStepHFInstall, common.ImageModelAcquisitionS3Cached)
	if !ok || !strings.Contains(msg, "skipped") {
		t.Fatalf("step 5 gap fill: %q", msg)
	}
	msg, ok = imageBuildChecklistGapFill(imageBuildStepSyncModel, common.ImageModelAcquisitionS3Cached)
	if !ok || strings.Contains(msg, "skipped") {
		t.Fatalf("step 4 should be active copy: %q", msg)
	}
}

func TestImageBuildChecklistGapFill_HuggingFace(t *testing.T) {
	msg, ok := imageBuildChecklistGapFill(imageBuildStepSyncModel, common.ImageModelAcquisitionHuggingFace)
	if !ok || !strings.Contains(msg, "skipped") {
		t.Fatalf("step 4 HF gap fill: %q", msg)
	}
	msg, ok = imageBuildChecklistGapFill(imageBuildStepHFDownload, common.ImageModelAcquisitionHuggingFace)
	if !ok || strings.Contains(msg, "skipped") {
		t.Fatalf("step 3 HF should be download: %q", msg)
	}
}
