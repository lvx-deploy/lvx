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

package state

import (
	"testing"

	"lvx-deploy/internal/types/common"
)

func TestStagingWorkers_HasActiveStagingWorkers(t *testing.T) {
	tests := []struct {
		name    string
		workers StagingWorkers
		want    bool
	}{
		{
			name:    "empty",
			workers: StagingWorkers{},
			want:    false,
		},
		{
			name: "idle queue shell",
			workers: StagingWorkers{
				ModelStaging: common.StagingQueue{Version: 0, Tasks: []common.StagingTask{}},
			},
			want: false,
		},
		{
			name: "running worker",
			workers: StagingWorkers{
				ModelStaging: common.StagingQueue{
					Worker: &common.StagingWorkerSnapshot{
						InstanceID: "i-123",
						Status:     common.StagingWorkerStatusRunning,
					},
				},
			},
			want: true,
		},
		{
			name: "queued task",
			workers: StagingWorkers{
				ModelStaging: common.StagingQueue{
					Tasks: []common.StagingTask{{
						Status: common.StagingTaskStatusQueued,
					}},
				},
			},
			want: true,
		},
		{
			name: "stopped worker only",
			workers: StagingWorkers{
				ModelStaging: common.StagingQueue{
					Worker: &common.StagingWorkerSnapshot{
						InstanceID: "i-123",
						Status:     common.StagingWorkerStatusStopped,
					},
				},
			},
			want: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := tt.workers.HasActiveStagingWorkers(); got != tt.want {
				t.Fatalf("HasActiveStagingWorkers() = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestStagingWorkers_Idle(t *testing.T) {
	if !(StagingWorkers{}).Idle() {
		t.Fatal("empty workers should be idle")
	}
	idleShell := StagingWorkers{ModelStaging: common.StagingQueue{Version: 0}}
	if !idleShell.Idle() {
		t.Fatal("version-0 empty queue should be idle")
	}
	active := StagingWorkers{ModelStaging: common.StagingQueue{
		Tasks: []common.StagingTask{{Status: common.StagingTaskStatusRunning}},
	}}
	if active.Idle() {
		t.Fatal("running task should not be idle")
	}
}
