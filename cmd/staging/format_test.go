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
	"strings"
	"testing"
	"time"

	"lvx-deploy/internal/clioutput"
	"lvx-deploy/internal/clioutput/styles"
	"lvx-deploy/internal/types/common"
	"lvx-deploy/internal/types/plan"
	"lvx-deploy/internal/types/state"
)

func TestFormatStagingStatusOmitHeader(t *testing.T) {
	t.Parallel()
	sty := styles.New(false)
	statePrj := state.Project{
		Name: "demo",
		ID:   "prj-test",
		Provider: state.ProjectProvider{
			AWS: &state.ProviderAWS{Region: "us-west-2", AccountID: "123456789012"},
		},
	}
	full := FormatStagingStatus(sty, statePrj, nil, false, false)
	body := FormatStagingStatus(sty, statePrj, nil, true, false)
	if strings.Contains(body, "LVX Deploy Staging") {
		t.Fatalf("body repeats header:\n%s", body)
	}
	trim := func(s string) string { return strings.TrimRight(s, "\n") }
	if !strings.HasSuffix(trim(full), trim(body)) {
		t.Fatalf("full should end with omit-header body\nfull=%q\nbody=%q", full, body)
	}
}

func TestFormatStagingStatusEmptyGolden(t *testing.T) {
	sty := styles.New(false)
	got := FormatStagingStatus(sty, state.Project{}, nil, false, false)
	clioutput.AssertDocumentInvariants(t, "staging_empty", got)
	clioutput.AssertGolden(t, "staging_empty", got)
}

func TestFormatStagingStatusVerbosePipelineHealthNote(t *testing.T) {
	sty := styles.New(false)
	stateProject := state.Project{
		Images: []state.Image{{
			Component: state.ComponentIDName("img-1", "bundle-a"),
			Status:    state.ImageStatusError,
			Build: state.ImageBuild{
				Error: &common.StagingError{
					Message:     "health check timed out",
					Diagnostics: []string{"Container: running; exit code: 0; OOM killed: false", "ValueError: unsupported model architecture"},
				},
			},
		}},
	}
	planImages := []plan.Image{{
		Component: plan.ComponentID("img-1"),
		Resolved: &plan.ImageResolution{
			Model: plan.ImageModelSnapshot{
				Source: common.ModelSource{
					Type: common.ModelSourceTypeHuggingFace,
					HuggingFace: &common.ModelSourceHuggingFace{
						PipelineTag: "text-to-video",
					},
				},
			},
			Runtime: plan.ImageRuntimeSnapshot{Type: plan.RuntimeTypeVLLM},
		},
	}}

	got := FormatStagingStatus(sty, stateProject, planImages, false, true)
	if !strings.Contains(got, "inference images require text-generation") || strings.Contains(got, "vllm-omni") {
		t.Fatalf("status missing pipeline hint:\n%s", got)
	}
	if strings.Contains(got, "Embedding-only") {
		t.Fatalf("status kept the generic embedding note:\n%s", got)
	}
	for _, line := range stateProject.Images[0].Build.Error.Diagnostics {
		if !strings.Contains(got, line) {
			t.Fatalf("status missing worker diagnostic %q:\n%s", line, got)
		}
	}

	compact := FormatStagingStatus(sty, stateProject, planImages, false, false)
	if strings.Contains(compact, "unsupported model architecture") || strings.Contains(compact, "inference images require text-generation") {
		t.Fatalf("compact status leaked verbose diagnostics:\n%s", compact)
	}
	if !strings.Contains(compact, "Run `lvx staging -v` for captured diagnostics") {
		t.Fatalf("compact status missing verbose hint:\n%s", compact)
	}
}

func TestStagingCommandHasVerboseFlag(t *testing.T) {
	flag := Cmd.Flags().Lookup("verbose")
	if flag == nil || flag.Shorthand != "v" {
		t.Fatalf("verbose flag = %#v", flag)
	}
}

func TestModelStagingDetailActiveTaskOverridesReadyModel(t *testing.T) {
	t.Parallel()
	completed := time.Now().Add(-6 * time.Hour)
	model := state.Model{
		Status: state.ModelStatusReady,
		Staging: state.ModelStaging{
			CompletedAt: &completed,
		},
	}
	task := &common.StagingTask{
		ID:      "tsk-recovery",
		Status:  common.StagingTaskStatusRunning,
		Attempt: 2,
		Progress: common.StagingProgress{
			Phase: common.StagingPhaseDownloading,
		},
	}

	status, detail := modelStagingDetail(model, task, "")
	if status != common.StagingTaskStatusRunning {
		t.Fatalf("status = %q, want %q", status, common.StagingTaskStatusRunning)
	}
	if strings.Contains(detail, "completed") || strings.Contains(detail, "ready") {
		t.Fatalf("active task rendered stale model readiness: %q", detail)
	}
	if !strings.Contains(detail, "attempt 2") {
		t.Fatalf("active task detail = %q, want retry attempt", detail)
	}
}

func TestModelRowLinesCancelledTaskOverridesReadyModelAndShowsError(t *testing.T) {
	t.Parallel()
	model := state.Model{
		Component: state.ComponentIDName("mdl-ready", "recovery-model"),
		Status:    state.ModelStatusReady,
	}
	task := &common.StagingTask{
		ID:      "tsk-cancelled",
		Status:  common.StagingTaskStatusCancelled,
		Attempt: 1,
		Error:   &common.StagingError{Message: "staging cancelled by user"},
	}

	got := strings.Join(modelRowLines(model, task, "", styles.New(false)), "\n")
	if !strings.Contains(got, "CANCELLED") || !strings.Contains(got, "staging cancelled by user") {
		t.Fatalf("cancelled task did not override ready model:\n%s", got)
	}
}

func TestFormatStagingStatusActiveGolden(t *testing.T) {
	sty := styles.New(false)
	got := FormatStagingStatus(sty, stagingStatusFixtureProject(), nil, false, false)
	clioutput.AssertDocumentInvariants(t, "staging_active", got)
	clioutput.AssertGolden(t, "staging_active", got)
}

func stagingStatusFixtureProject() state.Project {
	completed := time.Now().Add(-2 * time.Hour)
	launched := time.Now().Add(-5 * time.Minute)
	heartbeat := time.Now().Add(-30 * time.Second)

	return state.Project{
		Name: "demo",
		ID:   "prj-test",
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
}

func TestImageBuildFailureGolden(t *testing.T) {
	const id = "img-xvftw3r3"
	img := plan.Image{Component: plan.ComponentIDName(id, "recovery-trial"), InstanceType: "g6.2xlarge",
		Inference: plan.ImageInference{RuntimeArgs: map[string]string{"max-model-len": "8192"}}, Resolved: &plan.ImageResolution{
			Model:       plan.ImageModelSnapshot{Ref: "Qwen/Qwen3.5-9B"},
			Runtime:     plan.ImageRuntimeSnapshot{Type: plan.RuntimeTypeVLLM, Tag: "v0.34.0"},
			Fingerprint: "same",
		}}
	exit, killed := 1, false
	si := state.Image{Component: state.ComponentIDName(id, img.Name), Status: state.ImageStatusError, Build: state.ImageBuild{
		Status:      common.StagingTaskStatusFailed,
		Inputs:      &state.ImageBuildInputs{Fingerprint: "same", InstanceType: img.InstanceType, RuntimeArgs: map[string]string{"max-model-len": "8192"}},
		Destination: state.ImageDestination{Fingerprint: "same"},
		Error: &common.StagingError{
			Message:   "inference container stopped before becoming healthy\nCloudWatch logs: <attempt link>",
			Container: &common.StagingContainerFailure{Status: "exited", ExitCode: &exit, OOMKilled: &killed},
			Diagnostics: []string{"Container: exited; exit code: 1; OOM killed: false",
				"Container startup errors and recent logs:",
				"ValueError: max_num_seqs (256) exceeds available Mamba cache blocks (241).",
			},
		},
	}}
	for _, tc := range []struct {
		name    string
		verbose bool
	}{{"image_build_failed", false}, {"image_build_failed_verbose", true}} {
		got := FormatStagingStatus(styles.New(false), state.Project{Images: []state.Image{si}}, []plan.Image{img}, true, tc.verbose)
		clioutput.AssertDocumentInvariants(t, tc.name, got)
		clioutput.AssertGolden(t, tc.name, got)
	}
}

func TestUnknownImageBuildFailureDiagnosisHints(t *testing.T) {
	rows := []state.Image{
		{Component: state.ComponentIDName("img-trial001", "first"), Status: state.ImageStatusError,
			Build: state.ImageBuild{Status: common.StagingTaskStatusFailed}},
		{Component: state.ComponentIDName("img-trial002", "second"), Status: state.ImageStatusError,
			Build: state.ImageBuild{Status: common.StagingTaskStatusFailed}},
	}
	for _, verbose := range []bool{false, true} {
		out := FormatStagingStatus(styles.New(false), state.Project{Images: rows}, nil, true, verbose)
		for _, row := range rows {
			if count := strings.Count(out, "lvx image diagnose "+row.ID); count != 1 {
				t.Fatalf("got %d hints for %s, want one:\n%s", count, row.ID, out)
			}
		}
	}
}
