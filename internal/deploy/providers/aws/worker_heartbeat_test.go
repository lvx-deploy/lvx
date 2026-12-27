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
	"time"

	"lvx-deploy/internal/types/common"
)

func TestIsWorkerUnresponsive(t *testing.T) {
	now := time.Date(2026, 7, 12, 12, 0, 0, 0, time.UTC)
	launched := now.Add(-12 * time.Minute)

	if isWorkerUnresponsive(now, now.Add(-5*time.Minute), time.Time{}) {
		t.Fatal("expected worker within launch window to stay alive")
	}

	if !isWorkerUnresponsive(now, launched, time.Time{}) {
		t.Fatal("expected missing heartbeat after launch timeout to be unresponsive")
	}

	recent := now.Add(-2 * time.Minute)
	if isWorkerUnresponsive(now, launched, recent) {
		t.Fatal("expected recent heartbeat to be responsive")
	}

	stale := now.Add(-15 * time.Minute)
	if !isWorkerUnresponsive(now, launched, stale) {
		t.Fatal("expected stale heartbeat to be unresponsive")
	}
}

func TestWorkerLaunchGraceActive(t *testing.T) {
	now := time.Date(2026, 7, 12, 12, 0, 0, 0, time.UTC)
	recent := now.Add(-workerFirstHeartbeatGrace / 2)
	old := now.Add(-workerFirstHeartbeatGrace)
	future := now.Add(time.Second)

	if !workerLaunchGraceActive(now, &common.StagingWorkerSnapshot{LaunchedAt: &recent}) {
		t.Fatal("expected recently launched worker to remain in grace")
	}
	if workerLaunchGraceActive(now, &common.StagingWorkerSnapshot{LaunchedAt: &old}) {
		t.Fatal("expected worker at grace boundary to require liveness check")
	}
	if !workerLaunchGraceActive(now, &common.StagingWorkerSnapshot{LaunchedAt: &future}) {
		t.Fatal("expected minor clock skew to remain in grace")
	}
	if workerLaunchGraceActive(now, nil) {
		t.Fatal("nil worker must not be in grace")
	}
}

func TestApplyWorkerHeartbeat(t *testing.T) {
	worker := &common.StagingWorkerSnapshot{}
	ts := time.Date(2026, 7, 12, 12, 0, 0, 0, time.UTC)
	applyWorkerHeartbeat(worker, &workerHeartbeatPayload{
		Phase:   "BOOTING",
		Message: "installing docker",
	}, &ts)

	if worker.Phase != common.StagingPhaseBooting {
		t.Fatalf("phase = %q, want BOOTING", worker.Phase)
	}
	if worker.BootMessage != "installing docker" {
		t.Fatalf("boot message = %q", worker.BootMessage)
	}
	if worker.LastHeartbeatAt == nil || !worker.LastHeartbeatAt.Equal(ts) {
		t.Fatalf("last heartbeat = %v, want %v", worker.LastHeartbeatAt, ts)
	}
}
