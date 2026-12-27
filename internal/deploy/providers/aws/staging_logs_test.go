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
	"testing"

	"lvx-deploy/internal/staging/cloudwatch"
	"lvx-deploy/internal/types/common"
	"lvx-deploy/internal/types/state"
)

func TestWorkerBootLogStream(t *testing.T) {
	got := cloudwatch.WorkerBootLogStream(WorkerKindModelStaging, 1)
	want := "model-staging-worker-001"
	if got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestNextWorkerLaunchOrdinal(t *testing.T) {
	if got := NextWorkerLaunchOrdinal(nil); got != 1 {
		t.Fatalf("nil infra = %d, want 1", got)
	}
	if got := NextWorkerLaunchOrdinal(&state.WorkerInfra{WorkerLaunchCount: 2}); got != 3 {
		t.Fatalf("increment = %d, want 3", got)
	}
}

func TestServiceInstanceLogStream(t *testing.T) {
	got := ServiceInstanceLogStream("i-0abc123", ServiceLogSuffixDocker)
	want := "i-0abc123-docker"
	if got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestFirstQueuedModelID(t *testing.T) {
	queue := &common.StagingQueue{
		Tasks: []common.StagingTask{
			{Status: common.StagingTaskStatusSucceeded, ModelID: "mdl-old"},
			{Status: common.StagingTaskStatusQueued, ModelID: "mdl-next"},
		},
	}
	if got := firstQueuedModelID(queue); got != "mdl-next" {
		t.Fatalf("got %q", got)
	}
}
