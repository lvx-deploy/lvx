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

package staging

import (
	"bytes"
	"strings"
	"testing"
	"time"

	"lvx-deploy/internal/clioutput/styles"
	"lvx-deploy/internal/types/common"
	"lvx-deploy/internal/types/state"
)

func TestPrintStagingText_PlainNoANSI(t *testing.T) {
	completed := time.Now().Add(-2 * time.Hour)
	launched := time.Now().Add(-5 * time.Minute)
	heartbeat := time.Now().Add(-30 * time.Second)

	proj := state.Project{
		Models: []state.Model{
			{
				Component: state.ComponentIDName("mdl-ready", "tiny-model"),
				Status:    state.ModelStatusReady,
				Staging: state.ModelStaging{
					CompletedAt: &completed,
				},
			},
			{
				Component: state.ComponentIDName("mdl-err", "broken-model"),
				Status:    state.ModelStatusError,
				Staging: state.ModelStaging{
					Error: &common.StagingError{Message: "download failed\nmore detail"},
				},
			},
		},
		Images: []state.Image{
			{
				Component: state.ComponentIDName("img-1", "bundle-a"),
				Status:    state.ImageStatusError,
				Build: state.ImageBuild{
					Error: &common.StagingError{Message: "ami create failed"},
				},
			},
		},
		Provider: state.ProjectProvider{
			AWS: &state.ProviderAWS{
				Region: "us-west-2",
				TempEC2Workers: state.StagingWorkers{
					ModelStaging: common.StagingQueue{
						Worker: &common.StagingWorkerSnapshot{
							InstanceID:      "i-abc123",
							Status:          common.StagingWorkerStatusRunning,
							LaunchedAt:      &launched,
							LastHeartbeatAt: &heartbeat,
							LogGroupName:    "/lvx-deploy/staging",
						},
					},
				},
			},
		},
	}

	var buf bytes.Buffer
	printStagingText(&buf, proj, styles.New(false))
	out := buf.String()

	for _, want := range []string{
		"Model Staging",
		"Image Build",
		"tiny-model",
		"SUCCEEDED",
		"broken-model",
		"FAILED",
		"download failed",
		"bundle-a",
		"Worker:",
		"i-abc123",
		"RUNNING",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("output missing %q\n---\n%s", want, out)
		}
	}

	if strings.Contains(out, "\x1b[") {
		t.Fatalf("expected no ANSI escapes with styles disabled, got:\n%s", out)
	}
}

func TestPrintStagingText_EmptySections(t *testing.T) {
	var buf bytes.Buffer
	printStagingText(&buf, state.Project{}, styles.New(false))
	out := buf.String()

	for _, want := range []string{
		"No models",
		"No images",
		"Worker:  none",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("output missing %q\n---\n%s", want, out)
		}
	}
}
