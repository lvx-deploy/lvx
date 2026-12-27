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

package aws

import (
	"lvx-deploy/internal/deploy/providers/aws/workers/imagebuild"
	"strings"
	"testing"

	"lvx-deploy/internal/types/common"
	"lvx-deploy/internal/types/plan"
	"lvx-deploy/internal/types/state"
)

func TestE2EStubFailedImageBuildsProducesTerminalFailure(t *testing.T) {
	worker := &common.StagingWorkerSnapshot{
		InstanceID: "i-e2ebuild",
		Status:     common.StagingWorkerStatusRunning,
	}
	before := []state.Image{{
		Component: state.Component{ID: "img-build001", Name: "bundle"},
		Status:    state.ImageStatusBuilding,
		Build: state.ImageBuild{
			Status: common.StagingTaskStatusRunning,
			Worker: worker,
		},
	}}

	got := imagebuild.E2eStubFailedImageBuilds([]plan.Image{{
		Component: plan.Component{ID: "img-build001", Name: "bundle"},
	}}, before)
	if len(got) != 1 {
		t.Fatalf("image count = %d, want 1", len(got))
	}
	failed := got[0]
	if failed.Status != state.ImageStatusError {
		t.Fatalf("image status = %q, want ERROR", failed.Status)
	}
	if failed.Build.Status != common.StagingTaskStatusFailed {
		t.Fatalf("build status = %q, want FAILED", failed.Build.Status)
	}
	if failed.Build.Error == nil || !strings.Contains(failed.Build.Error.Summary, "exited with code 1") {
		t.Fatalf("failure summary = %#v", failed.Build.Error)
	}
	if failed.Build.CompletedAt == nil || failed.Build.UpdatedAt == nil {
		t.Fatal("terminal failure timestamps are required")
	}
	if failed.Build.Worker == nil || failed.Build.Worker.Status != common.StagingWorkerStatusStopped {
		t.Fatalf("worker = %#v, want STOPPED", failed.Build.Worker)
	}
	if before[0].Build.Worker.Status != common.StagingWorkerStatusRunning {
		t.Fatalf("input worker was mutated: %#v", before[0].Build.Worker)
	}
}
