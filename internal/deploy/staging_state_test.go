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
	"testing"

	"lvx-deploy/internal/types/common"
)

func TestStagingQueueForState(t *testing.T) {
	queue := &common.StagingQueue{
		Tasks: []common.StagingTask{
			{ID: "tsk-failed", Status: common.StagingTaskStatusFailed},
			{ID: "tsk-done", Status: common.StagingTaskStatusSucceeded},
			{ID: "tsk-active", Status: common.StagingTaskStatusQueued},
		},
	}
	trimmed := stagingQueueForState(queue)
	if len(trimmed.Tasks) != 1 || trimmed.Tasks[0].ID != "tsk-active" {
		t.Fatalf("unexpected %+v", trimmed)
	}
	if stagingQueueForState(nil).Tasks != nil {
		t.Fatal("expected empty queue for nil input")
	}
}
