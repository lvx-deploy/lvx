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
	"context"
	"encoding/json"
	"testing"
	"time"

	"lvx-deploy/internal/defaults"
	"lvx-deploy/internal/types/common"
)

func TestOverlayRunningModelProgress(t *testing.T) {
	started := time.Date(2026, 10, 22, 23, 32, 21, 0, time.UTC)
	fresh := started.Add(5 * time.Minute)
	stale := started.Add(-time.Hour)

	progressBody := func(msg string, updated time.Time) []byte {
		b, err := json.Marshal(common.StagingProgress{
			Phase:     common.StagingPhase("DOWNLOADING"),
			Percent:   30,
			Message:   msg,
			UpdatedAt: &updated,
		})
		if err != nil {
			t.Fatalf("marshal progress: %v", err)
		}
		return b
	}

	client := &fakeManifestS3{progress: map[string][]byte{
		defaults.ModelStagingProgressKey("mdl-running"): progressBody("downloaded 6/12 files", fresh),
		defaults.ModelStagingProgressKey("mdl-stale"):   progressBody("already staged", stale),
		defaults.ModelStagingProgressKey("mdl-queued"):  progressBody("should not apply", fresh),
	}}
	queue := &common.StagingQueue{Tasks: []common.StagingTask{
		{ID: "tsk-1", ModelID: "mdl-running", Status: common.StagingTaskStatusRunning, StartedAt: &started},
		{ID: "tsk-2", ModelID: "mdl-stale", Status: common.StagingTaskStatusRunning, StartedAt: &started},
		{ID: "tsk-3", ModelID: "mdl-queued", Status: common.StagingTaskStatusQueued},
		{ID: "tsk-4", ModelID: "mdl-missing", Status: common.StagingTaskStatusRunning, StartedAt: &started},
	}}

	overlayRunningModelProgress(context.Background(), client, "bucket", queue)

	if got := queue.Tasks[0].Progress; got.Message != "downloaded 6/12 files" || got.Percent != 30 {
		t.Fatalf("running task progress = %+v", got)
	}
	for _, i := range []int{1, 2, 3} {
		if got := queue.Tasks[i].Progress; got.Message != "" {
			t.Fatalf("task %s progress = %+v, want empty", queue.Tasks[i].ID, got)
		}
	}
}
