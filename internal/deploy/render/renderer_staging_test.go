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
	"time"

	"lvx-deploy/internal/types/common"
	"lvx-deploy/internal/types/plan"
	"lvx-deploy/internal/types/state"
)

func TestFormatStagingProgressMessage(t *testing.T) {
	t.Run("message only", func(t *testing.T) {
		task := common.StagingTask{
			Progress: common.StagingProgress{
				Message: "pulling runtime image",
			},
		}
		if got := formatStagingProgressMessage(task); got != "pulling runtime image" {
			t.Fatalf("got %q", got)
		}
	})
	t.Run("image build step index", func(t *testing.T) {
		task := common.StagingTask{
			Progress: common.StagingProgress{
				Step:    12,
				Steps:   12,
				Message: "Waiting for disk snapshot and launch image to become available (may take 30+ minutes)",
			},
		}
		want := "12/12 Waiting for disk snapshot and launch image to become available (may take 30+ minutes)"
		if got := formatStagingProgressMessage(task); got != want {
			t.Fatalf("got %q want %q", got, want)
		}
	})
	t.Run("image build skipped step", func(t *testing.T) {
		task := common.StagingTask{
			Progress: common.StagingProgress{
				Step:    3,
				Steps:   12,
				Message: "Downloading model from Hugging Face - skipped (already in project storage)",
			},
		}
		want := "3/12 Downloading model from Hugging Face - skipped (already in project storage)"
		if got := formatStagingProgressMessage(task); got != want {
			t.Fatalf("got %q want %q", got, want)
		}
	})
}

func TestImageBuildAssetLabel(t *testing.T) {
	tests := []struct {
		name, id, want string
	}{
		{"tinyll", "img-abc", "tinyll (img-abc)"},
		{"", "img-abc", "img-abc"},
		{"img-abc", "img-abc", "img-abc"},
		{"bundle", "img-1", "bundle (img-1)"},
	}
	for _, tc := range tests {
		if got := imageBuildAssetLabel(tc.name, tc.id); got != tc.want {
			t.Errorf("imageBuildAssetLabel(%q, %q) = %q, want %q", tc.name, tc.id, got, tc.want)
		}
	}
}

func TestImageBuildWatch_FlushesUnprintedProgressOnSuccess(t *testing.T) {
	r, buf := testRenderer(false)
	building := []plan.Image{{Component: plan.ComponentIDName("img-1", "tiny")}}

	running := func(progress common.StagingProgress) []state.Image {
		return []state.Image{{
			Component: state.ComponentIDName("img-1", "tiny"),
			Status:    state.ImageStatusBuilding,
			Build: state.ImageBuild{
				Status:   common.StagingTaskStatusRunning,
				Progress: progress,
			},
		}}
	}
	succeeded := []state.Image{{
		Component: state.ComponentIDName("img-1", "tiny"),
		Status:    state.ImageStatusReady,
		Build: state.ImageBuild{
			Status: common.StagingTaskStatusSucceeded,
			Progress: common.StagingProgress{
				Phase:   common.StagingPhaseCompleted,
				Percent: 100,
				Message: "built ami-abc",
				Step:    12,
				Steps:   12,
			},
		},
	}}

	r.StartImageBuildWatch(false)
	r.UpdateImageBuildWatch(running(common.StagingProgress{
		Step: 11, Steps: 12, Message: "Launch image registered (ami-abc)",
	}), building, nil)
	r.UpdateImageBuildWatch(running(common.StagingProgress{
		Step: 12, Steps: 12, Message: "Waiting for disk snapshot and launch image to become available (may take 30+ minutes)",
	}), building, nil)
	r.UpdateImageBuildWatch(succeeded, building, nil)

	out := buf.String()
	if !strings.Contains(out, "12/12 Waiting for disk snapshot and launch image to become available") {
		t.Fatalf("expected flushed step 12 line before success, got:\n%s", out)
	}
	if !strings.Contains(out, "Completed image build") {
		t.Fatalf("expected success line, got:\n%s", out)
	}
}

func TestImageBuildChecklist_CatchUpMissingSteps_HuggingFace(t *testing.T) {
	r, buf := testRenderer(false)
	building := []plan.Image{{Component: plan.ComponentIDName("img-1", "tiny")}}

	progress := func(step int, message string) []state.Image {
		return []state.Image{{
			Component: state.ComponentIDName("img-1", "tiny"),
			Status:    state.ImageStatusBuilding,
			Build: state.ImageBuild{
				Status: common.StagingTaskStatusRunning,
				Destination: state.ImageDestination{
					ModelAcquisition: common.ImageModelAcquisitionHuggingFace,
				},
				Progress: common.StagingProgress{
					Step:    step,
					Steps:   12,
					Message: message,
				},
			},
		}}
	}

	r.StartImageBuildWatch(false)
	r.UpdateImageBuildWatch(progress(4, "Copying staged model onto build worker for bake - skipped (loaded from Hugging Face download)"), building, nil)
	r.UpdateImageBuildWatch(progress(7, "Starting inference container"), building, nil)

	out := buf.String()
	if !strings.Contains(out, "4/12 Copying staged model onto build worker for bake - skipped") {
		t.Fatalf("missing step 4 not-needed line:\n%s", out)
	}
	if !strings.Contains(out, "5/12 Installing model artifacts for container") {
		t.Fatalf("expected catch-up for step 5:\n%s", out)
	}
	if !strings.Contains(out, "6/12 Persisting model to project storage") {
		t.Fatalf("expected catch-up for step 6:\n%s", out)
	}
	if !strings.Contains(out, "7/12 Starting inference container") {
		t.Fatalf("missing step 7:\n%s", out)
	}
}

func TestImageBuildChecklist_FreshDeployGapFillUsesTimestampLines(t *testing.T) {
	r, buf := testRenderer(false)
	building := []plan.Image{{Component: plan.ComponentIDName("img-1", "tinyll7")}}

	stateImages := func(step int, message string) []state.Image {
		return []state.Image{{
			Component: state.ComponentIDName("img-1", "tinyll7"),
			Status:    state.ImageStatusBuilding,
			Build: state.ImageBuild{
				Status: common.StagingTaskStatusRunning,
				Destination: state.ImageDestination{
					ModelAcquisition: common.ImageModelAcquisitionS3Cached,
				},
				Worker: &common.StagingWorkerSnapshot{
					InstanceID: "i-worker1",
					Status:     common.StagingWorkerStatusRunning,
				},
				Progress: common.StagingProgress{
					Step:    step,
					Steps:   12,
					Message: message,
				},
			},
		}}
	}

	r.StartImageBuildWatch(false)
	r.UpdateImageBuildWatch(stateImages(2, "Pulling runtime image"), building, nil)
	r.UpdateImageBuildWatch(stateImages(4, "Copying staged model onto build worker for bake"), building, nil)

	out := buf.String()
	if !strings.Contains(out, "… 3/12 Downloading model from Hugging Face - skipped") {
		t.Fatalf("expected timestamped gap-fill for step 3:\n%s", out)
	}
}

func TestImageBuildChecklist_CatchUpMissingSteps_S3Cached(t *testing.T) {
	r, buf := testRenderer(false)
	building := []plan.Image{{Component: plan.ComponentIDName("img-1", "tiny")}}

	stateImages := func(step int, message string) []state.Image {
		return []state.Image{{
			Component: state.ComponentIDName("img-1", "tiny"),
			Status:    state.ImageStatusBuilding,
			Build: state.ImageBuild{
				Status: common.StagingTaskStatusRunning,
				Destination: state.ImageDestination{
					ModelAcquisition: common.ImageModelAcquisitionS3Cached,
				},
				Progress: common.StagingProgress{
					Step:    step,
					Steps:   12,
					Message: message,
				},
			},
		}}
	}

	r.StartImageBuildWatch(true)
	r.UpdateImageBuildWatch(stateImages(2, "Pulling runtime image"), building, nil)
	r.UpdateImageBuildWatch(stateImages(7, "Starting inference container"), building, nil)

	out := buf.String()
	if !strings.Contains(out, "3/12 Downloading model from Hugging Face - skipped") {
		t.Fatalf("expected step 3 not-needed catch-up, got:\n%s", out)
	}
	if strings.Contains(out, "[✓]") {
		t.Fatalf("step numbers alone must not generate completion checkmarks:\n%s", out)
	}
	if !strings.Contains(out, "[ ] 2/12 Pulling runtime image") {
		t.Fatalf("active step after catch-up should use pending checkbox line:\n%s", out)
	}
}

func TestImageBuildWatch_ResumeDoesNotLeadWithCurrentStep(t *testing.T) {
	r, buf := testRenderer(false)
	building := []plan.Image{{Component: plan.ComponentIDName("img-wm40lh4t", "tinyll6")}}
	stateImages := []state.Image{{
		Component: state.ComponentIDName("img-wm40lh4t", "tinyll6"),
		Status:    state.ImageStatusBuilding,
		Build: state.ImageBuild{
			Status: common.StagingTaskStatusRunning,
			Destination: state.ImageDestination{
				ModelAcquisition: common.ImageModelAcquisitionHuggingFace,
			},
			Worker: &common.StagingWorkerSnapshot{
				InstanceID: "i-0898ebddafa3c090d",
				Status:     common.StagingWorkerStatusRunning,
			},
			Progress: common.StagingProgress{
				Step:    12,
				Steps:   12,
				Message: "Waiting for disk snapshot and launch image to become available (may take 30+ minutes)",
				Checklist: []common.ImageBuildStepProgress{
					{Step: 1, Status: "completed", Message: "Booting image build worker (i-0898ebddafa3c090d)"},
					{Step: 2, Status: "completed", Message: "Pulling runtime image"},
					{Step: 12, Status: "running", Message: "Waiting for disk snapshot and launch image to become available (may take 30+ minutes)"},
				},
			},
		},
	}}

	r.StartImageBuildWatch(true)
	r.UpdateImageBuildWatch(stateImages, building, map[string]string{"img-wm40lh4t": "tinyll6"})
	out := buf.String()

	captionIdx := strings.Index(out, "Catching up on completed build steps from the worker")
	startIdx := strings.Index(out, "In-progress image build: tinyll6 (img-wm40lh4t)…")
	step1Idx := strings.Index(out, "  [✓] 1/12 Booting image build worker (i-0898ebddafa3c090d)")
	step12Marker := "[ ] 12/12 Waiting for disk snapshot"
	step12First := strings.Index(out, step12Marker)
	step12Last := strings.LastIndex(out, step12Marker)
	if captionIdx < 0 || startIdx < 0 || step1Idx < 0 || step12First < 0 {
		t.Fatalf("missing expected lines:\n%s", out)
	}
	if !(captionIdx < startIdx && startIdx < step1Idx && step1Idx < step12First) {
		t.Fatalf("want caption → starting → steps → current task order:\n%s", out)
	}
	if step12First != step12Last {
		t.Fatalf("12/12 should appear once on resume catch-up:\n%s", out)
	}
	if !strings.Contains(out, "  [✓] 2/12 Pulling runtime image") {
		t.Fatalf("gap-fill milestones should be indented success lines:\n%s", out)
	}
	if strings.Count(out, "[✓] 1/12 Booting image build worker") > 1 {
		t.Fatalf("worker boot catch-up must appear once:\n%s", out)
	}
}

func TestImageBuildWatch_ObservedParallelProgress(t *testing.T) {
	for _, reconnect := range []bool{false, true} {
		r, buf := testRenderer(false)
		r.liveFooter = false
		building := []plan.Image{{Component: plan.ComponentIDName("img-1", "tiny")}}
		images := []state.Image{{
			Component: state.ComponentIDName("img-1", "tiny"),
			Status:    state.ImageStatusBuilding,
			Build: state.ImageBuild{
				Status: common.StagingTaskStatusRunning,
				Progress: common.StagingProgress{
					Step: 6, Steps: 12,
					Activity: "Waiting for runtime image pull and staged model copy…",
					Checklist: []common.ImageBuildStepProgress{
						{Step: 2, Status: "running", Message: "Pulling runtime image"},
						{Step: 4, Status: "running", Message: "Copying staged model onto build worker for bake"},
						{Step: 6, Status: "skipped", Message: "Persisting model to project storage - skipped (already staged)"},
					},
				},
			},
		}}
		r.StartImageBuildWatch(reconnect)
		r.UpdateImageBuildWatch(images, building, nil)
		out := buf.String()
		for _, want := range []string{
			"[ ] 2/12 Pulling runtime image", "[ ] 4/12 Copying staged model",
			"[-] 6/12 Persisting model to project storage - skipped", "Waiting for runtime image pull and staged model copy…",
		} {
			if !strings.Contains(out, want) {
				t.Fatalf("missing %q:\n%s", want, out)
			}
		}
		if strings.Contains(out, "[✓]") || strings.Contains(out, "3/12") {
			t.Fatalf("must not infer step states from index 6:\n%s", out)
		}
		r.UpdateImageBuildWatch(images, building, nil)
		if buf.String() != out {
			t.Fatalf("identical poll repeated progress:\n%s", buf.String())
		}
		progress := &images[0].Build.Progress
		progress.Checklist[1].Status = "completed"
		progress.Activity = "Waiting for runtime image pull…"
		r.UpdateImageBuildWatch(images, building, nil)
		if !strings.Contains(buf.String(), "[✓] 4/12") || strings.Contains(buf.String(), "[✓] 2/12") || !strings.Contains(buf.String(), progress.Activity) {
			t.Fatalf("copy completion at the same high step index was lost:\n%s", buf.String())
		}
		progress.Checklist[0].Status = "completed"
		progress.Activity = ""
		progress.Step = 12
		progress.Checklist = append(progress.Checklist, common.ImageBuildStepProgress{Step: 12, Status: "running", Message: "Waiting for launch image"})
		r.UpdateImageBuildWatch(images, building, nil)
		progress.Checklist[3].Status = "completed"
		images[0].Status = state.ImageStatusReady
		images[0].Build.Status = common.StagingTaskStatusSucceeded
		r.UpdateImageBuildWatch(images, building, nil)
		if strings.Count(buf.String(), "[✓] 2/12") != 1 || strings.Count(buf.String(), "[✓] 12/12") != 1 {
			t.Fatalf("completion states must print once, including the terminal poll:\n%s", buf.String())
		}
	}
}

func TestImageBuildWatch_LabelsBackgroundUploadUntilItCompletes(t *testing.T) {
	r, buf := testRenderer(false)
	building := []plan.Image{{Component: plan.ComponentIDName("img-1", "tiny")}}
	images := []state.Image{{
		Component: state.ComponentIDName("img-1", "tiny"),
		Status:    state.ImageStatusBuilding,
		Build: state.ImageBuild{
			Status: common.StagingTaskStatusRunning,
			Progress: common.StagingProgress{
				Step: 6, Steps: 12,
				Activity: "Waiting for runtime image pull before starting the inference container…",
				Checklist: []common.ImageBuildStepProgress{
					{Step: 2, Status: "running", Message: "Pulling runtime image"},
					{Step: 4, Status: "skipped", Message: "Copying staged model onto build worker for bake - skipped (loaded from Hugging Face download)"},
					{Step: 6, Status: "running", Message: "Persisting model to project storage"},
				},
			},
		},
	}}
	r.StartImageBuildWatch(false)
	r.UpdateImageBuildWatch(images, building, nil)
	progress := &images[0].Build.Progress
	progress.Checklist[2].Status = "completed"
	r.UpdateImageBuildWatch(images, building, nil)
	for _, want := range []string{
		"[ ] 2/12 Pulling runtime image",
		"[-] 4/12 Copying staged model onto build worker for bake - skipped",
		"[ ] 6/12 Persisting model to project storage (in background)",
		progress.Activity,
		"[✓] 6/12 Persisting model to project storage\n",
	} {
		if !strings.Contains(buf.String(), want) {
			t.Fatalf("missing %q:\n%s", want, buf.String())
		}
	}
}

func TestImageBuildWatch_FooterBelowFirstLogLine(t *testing.T) {
	r, buf := testRenderer(true)
	building := []plan.Image{{Component: plan.ComponentIDName("img-tiny", "tinyll")}}
	stateImages := []state.Image{{
		Component: state.ComponentIDName("img-tiny", "tinyll"),
		Status:    state.ImageStatusBuilding,
		Build: state.ImageBuild{
			Status: common.StagingTaskStatusRunning,
		},
	}}

	r.StartImageBuildWatch(false)
	r.UpdateImageBuildWatch(stateImages, building, map[string]string{"img-tiny": "tinyll"})
	out := buf.String()

	idxTitle := strings.Index(out, "Building Images")
	idxStart := strings.Index(out, "Starting image build")
	idxElapsed := strings.Index(out, "elapsed")
	if idxTitle < 0 || idxStart < 0 || idxElapsed < 0 {
		t.Fatalf("missing sections in:\n%s", out)
	}
	if !(idxTitle < idxStart && idxStart < idxElapsed) {
		t.Fatalf("want title → log → footer order, got title@%d start@%d elapsed@%d\n%s", idxTitle, idxStart, idxElapsed, out)
	}
}

func TestImageBuildWatch_LabelsAndWorkerLine(t *testing.T) {
	r, buf := testRenderer(false)
	building := []plan.Image{{Component: plan.ComponentIDName("img-tiny", "tinyll")}}
	stateImages := []state.Image{{
		Component: state.ComponentIDName("img-tiny", "tinyll"),
		Status:    state.ImageStatusBuilding,
		Build: state.ImageBuild{
			Status: common.StagingTaskStatusRunning,
			Worker: &common.StagingWorkerSnapshot{
				InstanceID: "i-0d4e1bc918933af47",
				Status:     common.StagingWorkerStatusRunning,
			},
		},
	}}

	r.StartImageBuildWatch(false)
	r.UpdateImageBuildWatch(stateImages, building, map[string]string{"img-tiny": "tinyll"})
	out := buf.String()

	for _, want := range []string{
		"Starting image build: tinyll (img-tiny)…",
		"1/12 Booting image build worker (i-0d4e1bc918933af47)",
	} {
		if !strings.Contains(out, want) {
			t.Fatalf("missing %q in:\n%s", want, out)
		}
	}
	idxStart := strings.Index(out, "Starting image build")
	idxBoot := strings.Index(out, "1/12 Booting image build worker")
	if idxStart < 0 || idxBoot < 0 || idxStart > idxBoot {
		t.Fatalf("Starting line must precede worker boot line:\n%s", out)
	}
}

func TestModelStagingWatch_QueueBoardSnapshots(t *testing.T) {
	r, buf := testRenderer(false)
	queue := &common.StagingQueue{
		Worker: &common.StagingWorkerSnapshot{
			InstanceID: "i-worker",
			Status:     common.StagingWorkerStatusRunning,
		},
		Tasks: []common.StagingTask{
			{ID: "tsk-1", ModelID: "mdl-a", Status: common.StagingTaskStatusRunning, Progress: common.StagingProgress{Percent: 50, Phase: common.StagingPhase("DOWNLOAD")}},
			{ID: "tsk-2", ModelID: "mdl-b", Status: common.StagingTaskStatusQueued},
		},
	}
	names := map[string]string{"mdl-a": "alpha", "mdl-b": "beta"}

	r.StartModelStagingWatch()
	r.UpdateModelStagingWatch(queue, names)
	first := buf.String()
	if !strings.Contains(first, "alpha") || !strings.Contains(first, "beta") || !strings.Contains(first, " 50%") {
		t.Fatalf("expected both models on board:\n%s", first)
	}
	if !strings.Contains(first, "alpha (mdl-a)") || !strings.Contains(first, "beta (mdl-b)") {
		t.Fatalf("expected model name and id on each row:\n%s", first)
	}
	if !strings.Contains(first, "RUNNING\n\n  alpha") {
		t.Fatalf("expected a blank row between the worker and the queue:\n%s", first)
	}
	if strings.Contains(first, "Staging model ") {
		t.Fatalf("unexpected transition line:\n%s", first)
	}

	buf.Reset()
	r.UpdateModelStagingWatch(queue, names)
	if strings.Contains(buf.String(), "alpha") || strings.Contains(buf.String(), "Worker:") {
		t.Fatalf("identical queue should not reprint board, got:\n%s", buf.String())
	}

	queue.Tasks[0].Status = common.StagingTaskStatusSucceeded
	queue.Tasks[0].Progress = common.StagingProgress{}
	r.UpdateModelStagingWatch(queue, names)
	second := buf.String()
	if !strings.Contains(second, "SUCCEEDED") || !strings.Contains(second, "alpha") {
		t.Fatalf("expected updated snapshot:\n%s", second)
	}
	if !strings.Contains(second, "RUNNING\n\n  alpha") {
		t.Fatalf("expected a blank row between the worker and the queue:\n%s", second)
	}
}

func TestModelStagingWatch_LiveBoardRedrawsInPlace(t *testing.T) {
	r, buf := testRenderer(false)
	defer r.endDeployFooter()
	launched := time.Date(2026, 8, 10, 10, 0, 0, 0, time.UTC)
	queue := &common.StagingQueue{
		Worker: &common.StagingWorkerSnapshot{
			InstanceID: "i-worker",
			Status:     common.StagingWorkerStatusRunning,
			LaunchedAt: &launched,
		},
		Tasks: []common.StagingTask{
			{ID: "tsk-1", ModelID: "mdl-a", Status: common.StagingTaskStatusRunning, Progress: common.StagingProgress{Percent: 50, Phase: common.StagingPhase("DOWNLOAD")}},
		},
	}
	names := map[string]string{"mdl-a": "alpha"}

	r.StartModelStagingWatch()
	r.stopDeployFooterHeartbeat()
	r.UpdateModelStagingWatch(queue, names)

	buf.Reset()
	queue.Tasks[0].Status = common.StagingTaskStatusSucceeded
	queue.Tasks[0].Progress = common.StagingProgress{}
	r.UpdateModelStagingWatch(queue, names)
	second := buf.String()
	if !strings.Contains(second, "\x1b[") {
		t.Fatalf("expected in-place clear, got:\n%s", second)
	}
	if strings.Count(second, "Worker:") != 1 {
		t.Fatalf("redraw should write one worker line, got:\n%s", second)
	}
	if strings.Contains(second, "launched") {
		t.Fatalf("worker line should not include launch age:\n%s", second)
	}

	r.EndStagingWatch()
	out := buf.String()
	complete := strings.LastIndex(out, "Model staging complete")
	if complete < 0 {
		t.Fatalf("missing phase completion:\n%s", out)
	}
	clear := strings.LastIndex(out[:complete], "\x1b[J")
	if clear < 0 {
		t.Fatalf("expected committed board after overlay clear:\n%s", out)
	}
	tail := out[clear:complete]
	if strings.Count(tail, "Worker:") != 1 {
		t.Fatalf("committed board should contain one worker line:\n%s", tail)
	}
	if !strings.Contains(tail, "SUCCEEDED") {
		t.Fatalf("committed board should be the last snapshot:\n%s", tail)
	}
	if strings.Contains(tail, "50%") {
		t.Fatalf("committed board should drop the previous snapshot:\n%s", tail)
	}
}

func TestModelStagingWatch_NonTTYReprintsBoard(t *testing.T) {
	r, buf := testRenderer(false)
	r.liveFooter = false
	queue := &common.StagingQueue{
		Worker: &common.StagingWorkerSnapshot{
			InstanceID: "i-worker",
			Status:     common.StagingWorkerStatusRunning,
		},
		Tasks: []common.StagingTask{
			{ID: "tsk-1", ModelID: "mdl-a", Status: common.StagingTaskStatusQueued},
		},
	}
	names := map[string]string{"mdl-a": "alpha"}

	r.StartModelStagingWatch()
	r.UpdateModelStagingWatch(queue, names)
	queue.Tasks[0].Status = common.StagingTaskStatusSucceeded
	r.UpdateModelStagingWatch(queue, names)

	out := buf.String()
	if strings.Count(out, "Worker:") != 2 {
		t.Fatalf("non-TTY should append each snapshot, got:\n%s", out)
	}
	if strings.Contains(out, "\x1b[") {
		t.Fatalf("non-TTY should not cursor-move:\n%s", out)
	}
}
