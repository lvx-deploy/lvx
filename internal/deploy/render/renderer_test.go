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
	"bytes"
	"strings"
	"testing"
	"time"

	"lvx-deploy/internal/clioutput"
	"lvx-deploy/internal/clioutput/styles"
	"lvx-deploy/internal/deploy/deployment"
	"lvx-deploy/internal/servicescaling"
	"lvx-deploy/internal/types/common"
	"lvx-deploy/internal/types/plan"
	"lvx-deploy/internal/types/state"
)

func testRenderer(enabled bool) (*Renderer, *bytes.Buffer) {
	var buf bytes.Buffer
	sty := styles.New(enabled)
	stream := clioutput.NewStreamWriter(&buf, sty)
	return &Renderer{
		out:            stream.W,
		stream:         stream,
		sty:            stream.Sty,
		clock:          time.Now,
		interactive:    true,
		liveFooter:     true,
		stepStartTimes: make(map[string]time.Time),
	}, &buf
}

func TestModelDeleteSuccessFallsBackToID(t *testing.T) {
	r, buf := testRenderer(false)

	r.OnModelDeleteStart("", "mdl-test01")
	r.OnModelDeleteSuccess("", "mdl-test01")

	out := buf.String()
	if !strings.Contains(out, "Model mdl-test01 deleted successfully") {
		t.Fatalf("missing model ID fallback:\n%s", out)
	}
	if strings.Contains(out, "Model  deleted successfully") {
		t.Fatalf("model delete success contains a blank label:\n%s", out)
	}
}

func TestModelStagingWatch_AppendsLines(t *testing.T) {
	r, buf := testRenderer(false)
	fixed := time.Date(2026, 8, 10, 10, 26, 0, 0, time.UTC)
	r.clock = func() time.Time { return fixed }

	queue := &common.StagingQueue{
		Worker: &common.StagingWorkerSnapshot{
			InstanceID: "i-model1",
			Status:     common.StagingWorkerStatusRunning,
		},
		Tasks: []common.StagingTask{
			{
				ID:      "tsk-1",
				ModelID: "mdl-1",
				Status:  common.StagingTaskStatusRunning,
				Progress: common.StagingProgress{
					Percent: 42,
					Phase:   common.StagingPhase("DOWNLOAD"),
				},
			},
		},
	}
	names := map[string]string{"mdl-1": "tiny-model"}

	r.StartModelStagingWatch()
	r.UpdateModelStagingWatch(queue, names)
	r.TickWatchHeartbeat()
	out := buf.String()

	for _, want := range []string{
		"Staging Models",
		"tiny-model",
		"i-model1",
		"RUNNING",
		" 42%",
		"download",
		"elapsed",
		WatchDetachHintModelStaging,
	} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q\n---\n%s", want, out)
		}
	}
	if strings.Contains(out, "Staging model ") || strings.Contains(out, "Staged model ") {
		t.Fatalf("expected queue board, not per-model transition lines:\n%s", out)
	}
}

func TestImageBuildWatch_AppendsLines(t *testing.T) {
	r, buf := testRenderer(false)
	building := []plan.Image{{Component: plan.ComponentIDName("img-1", "bundle-a")}}
	stateImages := []state.Image{{
		Component: state.ComponentIDName("img-1", "bundle-a"),
		Status:    state.ImageStatusBuilding,
		Build: state.ImageBuild{
			Status: common.StagingTaskStatusRunning,
			Progress: common.StagingProgress{
				Percent: 10,
				Phase:   common.StagingPhase("PACK"),
			},
		},
	}}

	r.StartImageBuildWatch(false)
	r.UpdateImageBuildWatch(stateImages, building, map[string]string{"img-1": "bundle-a"})
	r.TickWatchHeartbeat()
	out := buf.String()

	for _, want := range []string{
		"Building Images",
		"Starting image build: bundle-a (img-1)…",
		WatchDetachHintImageBuild,
	} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q\n---\n%s", want, out)
		}
	}
	if strings.Contains(out, "Image Build") {
		t.Fatalf("expected append-only log, not live table:\n%s", out)
	}
}

func TestServiceBootstrapWatch_FooterVariants(t *testing.T) {
	sharedWants := []string{
		"Starting service",
		"12:00:00",
		"srv-a",
		"DEPLOYING",
		"srv-b",
		"HEALTHY",
		"0s elapsed",
	}

	t.Run("plain content", func(t *testing.T) {
		r, buf := testRenderer(false)
		r.clock = func() time.Time { return fixedWatchTime() }
		r.StartServiceBootstrapWatch()
		r.UpdateServiceBootstrapWatch(sampleBootstrapStatuses())
		r.TickWatchHeartbeat()
		requireContainsAll(t, buf.String(), append(sharedWants, "(ℹ) "+WatchDetachHintBootstrap)...)
		requireContainsNone(t, buf.String(), "<!>")
	})

	t.Run("left-aligned watch heading", func(t *testing.T) {
		r, buf := testRenderer(false)
		r.StartServiceBootstrapWatch()
		want := "Starting service" + clioutput.ProgressEllipsis + "\n"
		if got := buf.String(); got != want {
			t.Fatalf("watch heading = %q, want %q", got, want)
		}
	})

	t.Run("blank after provision before bootstrap watch", func(t *testing.T) {
		r, buf := testRenderer(false)
		r.OnServiceProvisioned("tiny-s", common.ActionCreate, servicescaling.UpdateChangeNone)
		r.StartServiceBootstrapWatch()
		out := buf.String()
		if !strings.Contains(out, "starting inference server (usually 10-20 min)\n\nStarting service") {
			t.Fatalf("expected blank line between provision outcome and bootstrap subheading:\n%s", out)
		}
	})

	t.Run("deploy footer during watch", func(t *testing.T) {
		r, buf := testRenderer(false)
		defer r.endDeployFooter()
		start := time.Date(2026, 8, 10, 10, 0, 0, 0, time.UTC)
		now := start
		r.clock = func() time.Time { return now }
		r.Header()
		r.StartServiceBootstrapWatch()
		r.UpdateServiceBootstrapWatch([]deployment.ServiceBootstrapStatus{{
			ServiceName: "api",
			Healthy:     0,
			Total:       1,
			Summary:     "no instances registered yet",
		}})
		now = start.Add(45 * time.Second)
		r.TickWatchHeartbeat()
		out := buf.String()
		requireContainsAll(t, out, "elapsed")
		requireContainsNone(t, out, "registered yet\n\n\n")
	})

	t.Run("non live footer no ANSI", func(t *testing.T) {
		r, buf := testRenderer(false)
		r.liveFooter = false
		r.StartServiceBootstrapWatch()
		r.TickWatchHeartbeat()
		requireContainsAll(t, buf.String(), "elapsed")
		r.EndServiceBootstrapWatch()
		requireContainsNone(t, buf.String(), "\x1b[")
	})

	t.Run("non interactive timer only", func(t *testing.T) {
		r, buf := testRenderer(false)
		r.interactive = false
		r.StartServiceBootstrapWatch()
		r.UpdateServiceBootstrapWatch(nil)
		r.TickWatchHeartbeat()
		out := buf.String()
		requireContainsAll(t, out, "elapsed")
		requireContainsNone(t, out, "Press [enter]", "Service startup continues in AWS")
	})

	t.Run("success prints phase complete", func(t *testing.T) {
		r, buf := testRenderer(false)
		start := time.Date(2026, 8, 10, 10, 0, 0, 0, time.UTC)
		r.clock = func() time.Time { return start }
		r.StartServiceBootstrapWatch()
		start = start.Add(2 * time.Minute)
		r.clock = func() time.Time { return start }
		r.EndServiceBootstrapWatch()
		requireContainsAll(t, buf.String(), "Service startup complete", "2m 00s")
	})

	t.Run("failure skips phase complete before error", func(t *testing.T) {
		r, buf := testRenderer(false)
		r.StartServiceBootstrapWatch()
		r.EndServiceBootstrapWatchFailed()
		r.OnBootstrapFailed("service startup failed: Target.NotInUse")
		out := buf.String()
		requireContainsNone(t, out, "Service startup complete")
		requireContainsAll(t, out, "Target.NotInUse")
	})
}

func TestFormatWatchElapsed(t *testing.T) {
	cases := []struct {
		d    time.Duration
		want string
	}{
		{0, "0s"},
		{45 * time.Second, "45s"},
		{90 * time.Second, "1m 30s"},
		{8*time.Minute + 12*time.Second, "8m 12s"},
		{2*time.Hour + 3*time.Minute + 4*time.Second, "2h 03m 04s"},
	}
	for _, tc := range cases {
		if got := formatWatchElapsed(tc.d); got != tc.want {
			t.Errorf("formatWatchElapsed(%v)=%q want %q", tc.d, got, tc.want)
		}
	}
}

func TestTickWatchHeartbeat_RedrawsTimer(t *testing.T) {
	r, _ := testRenderer(false)
	start := time.Date(2026, 8, 10, 12, 0, 0, 0, time.UTC)
	now := start
	r.clock = func() time.Time { return now }

	r.StartServiceBootstrapWatch()

	now = start.Add(8*time.Minute + 12*time.Second)
	r.TickWatchHeartbeat()
	got := r.formatWatchFooterStatusLine()
	if got != "8m 12s elapsed" {
		t.Fatalf("got %q want %q", got, "8m 12s elapsed")
	}
}

func TestWatchFooter_ElapsedUsesDeployStart(t *testing.T) {
	r, _ := testRenderer(false)
	deployStart := time.Date(2026, 8, 10, 10, 0, 0, 0, time.UTC)
	watchStart := deployStart.Add(5 * time.Minute)
	now := watchStart
	r.clock = func() time.Time { return now }
	r.StartDeployment(deployStart, "")

	r.startWatch(watchFooterImageBuild, "hint")
	now = watchStart.Add(2 * time.Minute)
	got := r.formatWatchFooterStatusLine()

	if got != "7m 00s elapsed" {
		t.Fatalf("elapsed should count from deploy start, got %q", got)
	}
}

func TestDeploymentElapsed_LegacyResume(t *testing.T) {
	r, buf := testRenderer(true)
	start := time.Date(2026, 8, 10, 10, 0, 0, 0, time.UTC)
	r.clock = func() time.Time { return start.Add(38 * time.Second) }
	r.StartDeployment(start, "since resuming watch")
	qualifier := r.sty.Muted("since resuming watch")

	if got := r.formatWatchFooterStatusLine(); got != "38s elapsed "+qualifier {
		t.Fatalf("legacy footer = %q", got)
	}
	r.sty = styles.New(false)
	r.stream.Sty = r.sty
	r.Footer(false)
	if !strings.Contains(buf.String(), "Deployment complete! (38s since resuming watch)") {
		t.Fatalf("legacy completion should qualify elapsed time: %q", buf.String())
	}
}

func TestImageBuildWatch_SuppressesDuplicateWorkerAndProgress(t *testing.T) {
	r, buf := testRenderer(false)
	start := time.Date(2026, 8, 10, 12, 0, 0, 0, time.UTC)
	now := start
	r.clock = func() time.Time { return now }

	building := []plan.Image{{Component: plan.ComponentIDName("img-1", "tinyimg")}}
	running := func(workerPhase common.StagingPhase, progress common.StagingProgress) []state.Image {
		return []state.Image{{
			Component: state.ComponentIDName("img-1", "tinyimg"),
			Status:    state.ImageStatusBuilding,
			Build: state.ImageBuild{
				Status: common.StagingTaskStatusRunning,
				Worker: &common.StagingWorkerSnapshot{
					InstanceID: "i-worker1",
					Status:     common.StagingWorkerStatusRunning,
					Phase:      workerPhase,
				},
				Progress: progress,
			},
		}}
	}

	r.StartImageBuildWatch(false)
	r.UpdateImageBuildWatch(running("", common.StagingProgress{}), building, map[string]string{"img-1": "tinyimg"})

	now = start.Add(2*time.Minute + 31*time.Second)
	downloading := common.StagingProgress{
		Percent: 10,
		Phase:   common.StagingPhase("DOWNLOADING"),
		Message: "pulling runtime image",
	}
	r.UpdateImageBuildWatch(running("BOOT", downloading), building, map[string]string{"img-1": "tinyimg"})

	now = start.Add(5 * time.Minute)
	r.UpdateImageBuildWatch(running("BOOT", downloading), building, map[string]string{"img-1": "tinyimg"})

	out := buf.String()
	workerLines := strings.Count(out, "1/12 Booting image build worker (i-worker1)")
	if workerLines != 1 {
		t.Fatalf("worker line count=%d want 1\n%s", workerLines, out)
	}
	if !strings.Contains(out, "… pulling runtime image") {
		t.Fatalf("expected message-only progress line, got:\n%s", out)
	}
	if strings.Contains(out, "DOWNLOADING") || strings.Contains(out, "10%") {
		t.Fatalf("progress line must not include phase or percent:\n%s", out)
	}
	progressLines := strings.Count(out, "pulling runtime image")
	if progressLines != 1 {
		t.Fatalf("progress line count=%d want 1\n%s", progressLines, out)
	}
}

func TestImageBuildWatch_MultiImageProgressPrefix(t *testing.T) {
	r, buf := testRenderer(false)
	start := time.Date(2026, 8, 10, 12, 0, 0, 0, time.UTC)
	now := start
	r.clock = func() time.Time { return now }

	building := []plan.Image{
		{Component: plan.ComponentIDName("img-a", "llama-small")},
		{Component: plan.ComponentIDName("img-b", "")},
	}
	running := func(aProgress, bProgress common.StagingProgress) []state.Image {
		return []state.Image{
			{
				Component: state.ComponentIDName("img-a", "llama-small"),
				Status:    state.ImageStatusBuilding,
				Build: state.ImageBuild{
					Status:   common.StagingTaskStatusRunning,
					Progress: aProgress,
				},
			},
			{
				Component: state.ComponentIDName("img-b", ""),
				Status:    state.ImageStatusBuilding,
				Build: state.ImageBuild{
					Status:   common.StagingTaskStatusRunning,
					Progress: bProgress,
				},
			},
		}
	}

	r.StartImageBuildWatch(false)
	r.UpdateImageBuildWatch(running(common.StagingProgress{}, common.StagingProgress{}), building, map[string]string{
		"img-a": "llama-small",
		"img-b": "img-b",
	})

	now = start.Add(2 * time.Minute)
	r.UpdateImageBuildWatch(running(
		common.StagingProgress{Phase: common.StagingPhaseDownloading, Percent: 40, Message: "runtime image ready"},
		common.StagingProgress{Phase: common.StagingPhaseWarming, Percent: 55, Message: "starting inference container"},
	), building, map[string]string{
		"img-a": "llama-small",
		"img-b": "img-b",
	})

	out := buf.String()
	for _, want := range []string{
		"llama-small (img-a): runtime image ready",
		"img-b: starting inference container",
	} {
		if !strings.Contains(out, want) {
			t.Fatalf("missing %q in output:\n%s", want, out)
		}
	}
}

func TestComponentProgressPrefix(t *testing.T) {
	tests := []struct {
		name, id, want string
	}{
		{"llama-small", "img-a", "llama-small (img-a): "},
		{"img-b", "img-b", "img-b: "},
		{"", "img-c", "img-c: "},
		{"only-name", "", "only-name: "},
	}
	for _, tc := range tests {
		if got := componentProgressPrefix(tc.name, tc.id); got != tc.want {
			t.Fatalf("componentProgressPrefix(%q, %q) = %q, want %q", tc.name, tc.id, got, tc.want)
		}
	}
}

func TestImageBuildWatch_CurrentNotResetByWorkerOrProgress(t *testing.T) {
	r, _ := testRenderer(false)
	start := time.Date(2026, 8, 10, 12, 0, 0, 0, time.UTC)
	now := start
	r.clock = func() time.Time { return now }
	r.deployStartedAt = start

	building := []plan.Image{{Component: plan.ComponentIDName("img-1", "bundle-a")}}
	running := func(workerID, phase string, pct int) []state.Image {
		return []state.Image{{
			Component: state.ComponentIDName("img-1", "bundle-a"),
			Status:    state.ImageStatusBuilding,
			Build: state.ImageBuild{
				Status: common.StagingTaskStatusRunning,
				Worker: &common.StagingWorkerSnapshot{
					InstanceID: workerID,
					Status:     common.StagingWorkerStatusRunning,
					Phase:      common.StagingPhase("BOOT"),
				},
				Progress: common.StagingProgress{
					Percent: pct,
					Phase:   common.StagingPhase(phase),
				},
			},
		}}
	}

	r.StartImageBuildWatch(false)
	r.UpdateImageBuildWatch(running("i-worker1", "PACK", 10), building, map[string]string{"img-1": "bundle-a"})

	now = start.Add(3 * time.Minute)
	r.UpdateImageBuildWatch(running("i-worker2", "BAKE", 50), building, map[string]string{"img-1": "bundle-a"})

	got := r.formatWatchFooterStatusLine()
	if !strings.Contains(got, "3m 00s elapsed") {
		t.Fatalf("elapsed should count from deploy start, got %q", got)
	}
}

func TestPrintStepEvent_SuccessWithDuration(t *testing.T) {
	r, buf := testRenderer(false)
	start := time.Date(2026, 8, 10, 10, 26, 0, 0, time.UTC)
	r.clock = func() time.Time { return start }

	r.printStepEvent("", "step.vpc", "Create VPC", state.StatusRunning, "", "")
	start = start.Add(14 * time.Second)
	r.clock = func() time.Time { return start }
	r.printStepEvent("", "step.vpc", "Create VPC", state.StatusSuccess, "", "")

	out := buf.String()
	if !strings.Contains(out, "10:26:00") || !strings.Contains(out, "10:26:14") {
		t.Fatalf("missing timestamps:\n%s", out)
	}
	if !strings.Contains(out, "Creating VPC") || !strings.Contains(out, "Created VPC") || !strings.Contains(out, "14s") {
		t.Fatalf("missing step lines or duration:\n%s", out)
	}
	for _, line := range strings.Split(strings.TrimSpace(out), "\n") {
		if line == "" {
			continue
		}
		if strings.HasPrefix(line, " ") {
			t.Fatalf("log line should start at column 0, got %q\nfull output:\n%s", line, out)
		}
	}
}

func TestFooter_IncludesTotalElapsed(t *testing.T) {
	r, buf := testRenderer(false)
	start := time.Date(2026, 8, 10, 12, 0, 0, 0, time.UTC)
	now := start
	r.clock = func() time.Time { return now }
	r.deployStartedAt = start

	now = start.Add(3*time.Minute + 5*time.Second)
	r.Footer(false)
	out := buf.String()
	if !strings.Contains(out, "Deployment complete! (3m 05s)") {
		t.Fatalf("missing total elapsed in footer:\n%s", out)
	}
}

func TestEndStagingWatch_PrintsPhaseDuration(t *testing.T) {
	r, buf := testRenderer(false)
	defer r.endDeployFooter()
	start := time.Date(2026, 8, 10, 12, 0, 0, 0, time.UTC)
	now := start
	r.clock = func() time.Time { return now }

	r.Header()
	r.StartModelStagingWatch()
	now = start.Add(2 * time.Minute)
	r.EndStagingWatch()

	out := buf.String()
	if !strings.Contains(out, "Model staging complete") {
		t.Fatalf("missing phase completion:\n%s", out)
	}
	if !strings.Contains(out, "2m 00s") {
		t.Fatalf("missing phase duration:\n%s", out)
	}
}

func TestEndImageBuildWatchFailed_SkipsPhaseComplete(t *testing.T) {
	r, buf := testRenderer(false)
	defer r.endDeployFooter()
	r.Header()
	r.StartImageBuildWatch(false)
	r.EndImageBuildWatchFailed()

	if strings.Contains(buf.String(), "Image build complete") {
		t.Fatalf("failed watch must not claim completion:\n%s", buf.String())
	}
}

func TestEndModelStagingWatchFailed_SkipsPhaseComplete(t *testing.T) {
	r, buf := testRenderer(false)
	defer r.endDeployFooter()
	r.Header()
	r.StartModelStagingWatch()
	r.EndStagingWatchFailed()

	if strings.Contains(buf.String(), "Model staging complete") {
		t.Fatalf("failed watch must not claim completion:\n%s", buf.String())
	}
}

func TestImageBuildFailureHeading(t *testing.T) {
	failedA := state.Image{Component: state.ComponentID("img-a"), Status: state.ImageStatusError}
	failedB := state.Image{Component: state.ComponentID("img-b"), Status: state.ImageStatusError}
	readyB := state.Image{Component: state.ComponentID("img-b"), Status: state.ImageStatusReady}
	imageA := plan.Image{Component: plan.ComponentID("img-a")}
	imageB := plan.Image{Component: plan.ComponentID("img-b")}

	tests := []struct {
		name     string
		states   []state.Image
		building []plan.Image
		want     string
	}{
		{name: "single", states: []state.Image{failedA}, building: []plan.Image{imageA}, want: "Image build failed"},
		{name: "all", states: []state.Image{failedA, failedB}, building: []plan.Image{imageA, imageB}, want: "All image build tasks failed"},
		{name: "partial", states: []state.Image{failedA, readyB}, building: []plan.Image{imageA, imageB}, want: "Some image build tasks failed"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := imageBuildFailureHeading(tt.states, tt.building); got != tt.want {
				t.Fatalf("heading = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestEndStagingWatch_SkipsPhaseCompleteWhenDetached(t *testing.T) {
	r, buf := testRenderer(false)
	defer r.endDeployFooter()
	r.Header()
	r.StartImageBuildWatch(false)
	r.OnStagingSkipped()
	r.EndStagingWatch()

	out := buf.String()
	if strings.Contains(out, "Image build complete") {
		t.Fatalf("must not claim build complete after detach:\n%s", out)
	}
	if !strings.Contains(out, "Run `lvx deploy` again to resume in-flight deployment watch") {
		t.Fatalf("missing resume hint after detach:\n%s", out)
	}
}

func TestEndStagingWatch_DetachDoesNotRedrawLiveFooter(t *testing.T) {
	r, buf := testRenderer(true)
	defer r.endDeployFooter()
	r.Header()
	building := []plan.Image{{Component: plan.ComponentIDName("img-tiny", "tinyll")}}
	stateImages := []state.Image{{
		Component: state.ComponentIDName("img-tiny", "tinyll"),
		Status:    state.ImageStatusBuilding,
		Build: state.ImageBuild{
			Status: common.StagingTaskStatusRunning,
			Progress: common.StagingProgress{
				Step:    2,
				Steps:   12,
				Message: "Pulling runtime image",
			},
		},
	}}
	r.StartImageBuildWatch(false)
	r.UpdateImageBuildWatch(stateImages, building, map[string]string{"img-tiny": "tinyll"})
	r.EndStagingWatchAfterUserDetach()

	out := buf.String()
	detach := strings.Index(out, "Run `lvx deploy` again to resume in-flight deployment watch")
	if detach < 0 {
		t.Fatalf("missing detach hint:\n%s", out)
	}
	lineStart := strings.LastIndex(out[:detach], "\n") + 1
	line := out[lineStart : strings.Index(out[lineStart:], "\n")+lineStart]
	if strings.HasPrefix(line, " ") || strings.HasPrefix(line, "\t") {
		t.Fatalf("detach hint must start at column 0, got %q", line)
	}
	if strings.Contains(out[detach:], "Press [enter] to continue without waiting for the build") {
		t.Fatalf("live watch footer hint must not appear after detach resume hint:\n%s", out[detach:])
	}
	if strings.Contains(out[detach:], "elapsed") {
		t.Fatalf("live footer must not redraw after detach:\n%s", out[detach:])
	}
}

func TestFooter_Suppressed(t *testing.T) {
	t.Run("AfterWatchDetach", func(t *testing.T) {
		r, buf := testRenderer(false)
		r.Header()
		r.deployWatchDetached = true
		r.Footer(false)
		if strings.Contains(buf.String(), "Deployment complete!") {
			t.Fatalf("footer should be suppressed after watch detach:\n%s", buf.String())
		}
	})
	t.Run("WorkStillInFlight", func(t *testing.T) {
		r, buf := testRenderer(false)
		r.Header()
		r.Footer(true)
		if strings.Contains(buf.String(), "Deployment complete!") {
			t.Fatalf("footer should be suppressed when work still in flight:\n%s", buf.String())
		}
	})
}

func TestPrintTimestampLog_NoFooterBetweenLines(t *testing.T) {
	r, buf := testRenderer(false)
	r.liveFooter = true
	defer r.endDeployFooter()

	r.Header()
	r.printTimestampLog("16:17:31", "Creating VPC…")
	r.printTimestampLog("16:17:31", "[✓] Created VPC  0s")

	out := buf.String()
	if strings.Contains(out, "Creating VPC…\n\n16:17:31") {
		t.Fatalf("footer should not insert blank lines between log lines:\n%s", out)
	}
}

func TestPrintStepEvent_FastVsSlowSuccessLine(t *testing.T) {
	t.Run("FastOmitsSuccess", func(t *testing.T) {
		r, buf := testRenderer(false)
		fixed := time.Date(2026, 8, 10, 10, 26, 0, 0, time.UTC)
		r.clock = func() time.Time { return fixed }

		r.printStepEvent("", "step.s3", "Delete staged artifacts from S3", state.StatusRunning, "", "")
		r.printStepEvent("", "step.s3", "Delete staged artifacts from S3", state.StatusSuccess, "", "")

		out := strings.TrimSpace(buf.String())
		lines := strings.Split(out, "\n")
		if len(lines) != 1 {
			t.Fatalf("expected one line for fast step, got %d:\n%s", len(lines), out)
		}
		if strings.Contains(out, "Deleted staged artifacts from S3") {
			t.Fatalf("fast step should omit success line:\n%s", out)
		}
	})

	t.Run("SlowShowsSuccess", func(t *testing.T) {
		r, buf := testRenderer(false)
		start := time.Date(2026, 8, 10, 10, 26, 0, 0, time.UTC)
		r.clock = func() time.Time { return start }

		r.printStepEvent("", "step.nat", "Create NAT Gateway", state.StatusRunning, "", "")
		start = start.Add(clioutput.ProgressStepSuccessLogThreshold + time.Second)
		r.clock = func() time.Time { return start }
		r.printStepEvent("", "step.nat", "Create NAT Gateway", state.StatusSuccess, "", "")

		out := buf.String()
		if !strings.Contains(out, "Creating NAT Gateway") || !strings.Contains(out, "Created NAT Gateway") || !strings.Contains(out, "6s") {
			t.Fatalf("slow step should print running and success lines:\n%s", out)
		}
	})
}

func TestDeployFooter_TimerDuringWatchPhase(t *testing.T) {
	r, buf := testRenderer(false)
	r.liveFooter = true
	defer r.endDeployFooter()
	start := time.Date(2026, 8, 10, 10, 0, 0, 0, time.UTC)
	now := start
	r.clock = func() time.Time { return now }

	r.Header()
	r.startWatch(watchFooterBootstrap, "", "")
	r.deferWatchFooterRedraw = false
	now = start.Add(12 * time.Second)
	r.redrawDeployFooter()

	out := buf.String()
	if !strings.Contains(out, "12s elapsed") {
		t.Fatalf("expected deploy-wide timer during bootstrap watch:\n%s", out)
	}
}

func TestDeployFooter_LiveFooterDoesNotShiftSectionGaps(t *testing.T) {
	render := func(withFooter bool) string {
		r, buf := testRenderer(false)
		r.liveFooter = withFooter
		r.clock = func() time.Time { return time.Date(2026, 8, 10, 10, 0, 0, 0, time.UTC) }
		r.Header()
		r.printTimestampLog("16:17:31", "Creating VPC…")
		before := buf.Len()
		if withFooter {
			r.startWatch(watchFooterBootstrap, "", "")
			r.deferWatchFooterRedraw = false
			r.redrawDeployFooter()
			r.endDeployFooter()
			footer := buf.String()[before:]
			if !strings.Contains(footer, "elapsed") || !strings.HasSuffix(footer, "\x1b[J") {
				t.Fatalf("expected footer drawn then cleared:\n%q", footer)
			}
			buf.Truncate(before)
		}
		r.printDeployPhaseTitle("Services")
		return buf.String()
	}
	if got, want := render(true), render(false); got != want {
		t.Fatalf("live footer changed visible spacing:\ngot:  %q\nwant: %q", got, want)
	}
}

func TestDeployFooter_ShownDuringJournalComponent(t *testing.T) {
	r, buf := testRenderer(false)
	r.liveFooter = true
	defer r.endDeployFooter()
	start := time.Date(2026, 8, 10, 10, 0, 0, 0, time.UTC)
	now := start
	r.clock = func() time.Time { return now }
	r.Header()
	r.beginComponent("network-foundation")
	r.printStepEvent("", "step.vpc", "Create VPC", state.StatusRunning, "", "")
	now = start.Add(12 * time.Second)
	r.TickWatchHeartbeat()
	out := buf.String()
	if !strings.Contains(out, "12s elapsed") {
		t.Fatalf("journal component should show deploy footer:\n%s", out)
	}
}

func TestShouldShowDeployFooter_JournalLifecycle(t *testing.T) {
	r, _ := testRenderer(false)
	r.deployFooterActive = true
	if r.shouldShowDeployFooter() {
		t.Fatal("expected footer hidden before any h2 component")
	}
	r.beginComponent("network-foundation")
	if !r.shouldShowDeployFooter() {
		t.Fatal("expected footer during journal h2 component")
	}
	r.clearComponent("network-foundation")
	if r.shouldShowDeployFooter() {
		t.Fatal("expected footer hidden after component completes")
	}
}

func TestHeaderFooter_NoColorCodeConstants(t *testing.T) {
	r, buf := testRenderer(false)
	r.liveFooter = false
	r.PrintCommandHeader("demo", "prj-test", nil)
	r.Header()
	r.Footer(false)
	out := buf.String()
	if !strings.Contains(out, "Deploy") {
		t.Fatalf("missing command header: %q", out)
	}
	if !strings.Contains(out, "Deployment complete!") {
		t.Fatalf("missing footer: %q", out)
	}
	if strings.Contains(out, "\x1b[") {
		t.Fatalf("unexpected ANSI: %q", out)
	}
}

func TestFooter_PendingEndpointsWithCounts(t *testing.T) {
	r, buf := testRenderer(false)
	r.OnEndpointDeploySuccess("http-api", deployment.EndpointDeploySuccessInfo{BaseURL: "http://alb.example/v1"}, common.ActionCreate)
	r.TrackPendingEndpoint(deployment.PendingEndpointAction{
		Name:      "secure-api",
		WaitingOn: state.EndpointWaitingOnDNSValidation,
	})
	r.TrackDeferredKey(deployment.DeferredKeyAction{
		KeyName: "main-key",
		Reason:  "endpoint \"secure-api\" is waiting on DNS_VALIDATION",
	})
	r.Footer(false)
	out := buf.String()
	if !strings.Contains(out, "Deployment complete with pending actions") {
		t.Fatalf("missing pending banner:\n%s", out)
	}
	if !strings.Contains(out, "Endpoint secure-api waiting on DNS_VALIDATION") {
		t.Fatalf("missing waiting line:\n%s", out)
	}
	if !strings.Contains(out, "Key main-key deferred") {
		t.Fatalf("missing deferred key line:\n%s", out)
	}
	if !strings.Contains(out, "Endpoints: 1 active, 1 waiting") {
		t.Fatalf("missing outcome counts:\n%s", out)
	}
	if !strings.Contains(out, "  Endpoint secure-api waiting on DNS_VALIDATION") {
		t.Fatalf("expected indented pending endpoint line:\n%s", out)
	}
}

func TestOnEndpointWaiting_IncompleteDNSValidation(t *testing.T) {
	r, buf := testRenderer(false)
	r.OnEndpointWaiting("api", &deployment.EndpointDeployment{
		Status:    state.EndpointStatusWaiting,
		WaitingOn: state.EndpointWaitingOnDNSValidation,
		DNSInstructions: &deployment.EndpointDNSInstructions{
			Kind:    string(state.EndpointWaitingOnDNSValidation),
			Message: "ACM is still generating the DNS validation record. Wait about 30 seconds and run `lvx deploy` again.",
		},
	})
	out := buf.String()
	if strings.Contains(out, "Name:  \n") || strings.Contains(out, "Value: \n") {
		t.Fatalf("should not print empty record fields:\n%s", out)
	}
	if !strings.Contains(out, "ACM is still generating") {
		t.Fatalf("missing fallback message:\n%s", out)
	}
}

func TestOnEndpointWaiting_EndpointDNS(t *testing.T) {
	r, buf := testRenderer(false)
	r.OnEndpointWaiting("api", &deployment.EndpointDeployment{
		Status:    state.EndpointStatusWaiting,
		WaitingOn: state.EndpointWaitingOnEndpointDNS,
		DNSInstructions: &deployment.EndpointDNSInstructions{
			Kind:        string(state.EndpointWaitingOnEndpointDNS),
			Hostname:    "api.example.com",
			RecordType:  "CNAME",
			RecordName:  "api.example.com",
			RecordValue: "alb.example.com",
		},
	})
	out := buf.String()
	if !strings.Contains(out, "Point your hostname at the load balancer") {
		t.Fatalf("missing heading:\n%s", out)
	}
	if !strings.Contains(out, "Name:  api.example.com") {
		t.Fatalf("missing record name:\n%s", out)
	}
	if !strings.Contains(out, "the exact CNAME takes precedence over wildcards") {
		t.Fatalf("missing exact-record precedence note:\n%s", out)
	}
}

func TestOnDeploymentStart_AuthUploadStream(t *testing.T) {
	r, buf := testRenderer(false)
	r.OnDeploymentStart()
	r.Header()
	r.SimulateLvxAuthUpload([]string{"amd64"})
	out := buf.String()
	if !strings.Contains(out, "Starting Deployment") {
		t.Fatalf("missing session title:\n%q", out)
	}
	if !strings.Contains(out, "Staging Auth Sidecar Binaries") {
		t.Fatalf("expected auth phase heading:\n%q", out)
	}
	if !strings.Contains(out, "Uploading lvx-auth-amd64") {
		t.Fatalf("expected amd64 upload running line:\n%q", out)
	}
	if strings.Contains(out, "lvx-auth-arm64") {
		t.Fatalf("unexpected arm64 upload for x86_64 image build:\n%q", out)
	}
	if strings.Contains(out, "[✓] Upload complete") {
		t.Fatalf("fast upload steps should omit success lines:\n%q", out)
	}
}

func TestBootstrapHealthDetail_VerboseShowsALB(t *testing.T) {
	r, _ := testRenderer(false)
	r.verbose = true
	st := deployment.ServiceBootstrapStatus{
		Summary:    "instance i-abc: health check timed out (still booting?)",
		RawSummary: "i-abc=unhealthy (Target.Timeout)",
	}
	got := r.bootstrapHealthDetail(st)
	if !strings.Contains(got, "instance i-abc:") || !strings.Contains(got, "ALB: i-abc=unhealthy (Target.Timeout)") {
		t.Fatalf("got %q", got)
	}

	r.verbose = false
	got = r.bootstrapHealthDetail(st)
	if strings.Contains(got, "ALB:") {
		t.Fatalf("non-verbose should omit ALB detail: %q", got)
	}
}

func TestPrintCommandHeaderAfterPriorOutput(t *testing.T) {
	r, buf := testRenderer(false)
	_ = r.stream.WriteLine("prior")
	r.PrintCommandHeader("demo", "prj-test", []clioutput.HeaderEntry{{Key: "Provider", Value: "AWS"}, {Key: "Region", Value: "us-east-1"}})
	out := buf.String()
	if !strings.HasPrefix(out, "prior\n\nLVX Deploy\n") || !strings.Contains(out, "us-east-1") || strings.Contains(out, "Deploy Deploy") {
		t.Fatalf("header after prior output: %q", out)
	}
}
