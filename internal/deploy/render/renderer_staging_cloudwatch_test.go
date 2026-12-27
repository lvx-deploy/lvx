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

	"lvx-deploy/internal/clioutput"
	"lvx-deploy/internal/defaults"
	"lvx-deploy/internal/staging/cloudwatch"
	"lvx-deploy/internal/types/common"
	"lvx-deploy/internal/types/plan"
	"lvx-deploy/internal/types/state"
)

func TestImageBuildWatch_CloudWatchLinkOncePerSection(t *testing.T) {
	for _, tc := range []struct {
		name      string
		verbose   bool
		region    string
		reconnect bool
		live      bool
		wantLinks int
	}{
		{name: "verbose", verbose: true, region: "us-west-2", wantLinks: 1},
		{name: "live", verbose: true, region: "us-west-2", live: true, wantLinks: 1},
		{name: "reconnect", verbose: true, region: "us-west-2", reconnect: true, wantLinks: 1},
		{name: "non-verbose", region: "us-west-2"},
		{name: "no-region", verbose: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r, buf := testRenderer(false)
			r.WithVerbose(tc.verbose).WithAWSRegion(tc.region)
			r.liveFooter = tc.live
			group := defaults.CloudWatchImageBuildLogGroup("prj-1")
			building := []plan.Image{
				{Component: plan.ComponentIDName("img-1", "tiny")},
				{Component: plan.ComponentIDName("img-2", "other")},
			}
			images := []state.Image{
				{Component: state.ComponentIDName("img-1", "tiny")},
				{Component: state.ComponentIDName("img-2", "other")},
			}
			for i := range images {
				images[i].Build.Status = common.StagingTaskStatusRunning
				images[i].Build.Worker = &common.StagingWorkerSnapshot{
					InstanceID: "i-worker", Status: common.StagingWorkerStatusIdle,
					LogGroupName: group, LogStreamName: "image-build-worker-001",
				}
				if tc.reconnect {
					images[i].Build.Progress = common.StagingProgress{Step: 7, Steps: imageBuildChecklistTotal, Message: "Building image"}
				}
			}
			r.StartImageBuildWatch(tc.reconnect)
			r.UpdateImageBuildWatch(images, building, nil)
			for _, step := range []int{2, 7, 10} {
				images[0].Build.Worker.Status = common.StagingWorkerStatusRunning
				images[0].Build.Progress = common.StagingProgress{Step: step, Steps: imageBuildChecklistTotal, Message: "Building image"}
				r.UpdateImageBuildWatch(images, building, nil)
			}
			images[0].Build.Worker.InstanceID = "i-replacement"
			images[0].Build.Worker.LogStreamName = "image-build-worker-002"
			r.UpdateImageBuildWatch(images, building, nil)
			r.EndStagingWatch()

			out := buf.String()
			if got := strings.Count(out, "console.aws.amazon.com/cloudwatch"); got != tc.wantLinks {
				t.Fatalf("got %d CloudWatch links, want %d:\n%s", got, tc.wantLinks, out)
			}
			if tc.wantLinks > 0 {
				want := "Build logs in AWS CloudWatch: " + cloudwatch.LogGroupDeepLink(tc.region, group)
				if !strings.Contains(out, "Building Images\n\n"+want+"\n\n") {
					t.Fatalf("expected shared log group link directly under heading:\n%s", out)
				}
			}
		})
	}
}

func TestModelStagingWatch_VerbosePrintsCloudWatchLink(t *testing.T) {
	r, buf := testRenderer(false)
	r.WithVerbose(true).WithAWSRegion("us-west-2")

	queue := &common.StagingQueue{
		Worker: &common.StagingWorkerSnapshot{
			InstanceID:    "i-worker",
			Status:        common.StagingWorkerStatusRunning,
			LogGroupName:  defaults.CloudWatchModelStagingLogGroup("prj-1"),
			LogStreamName: "model-staging-worker-001",
		},
		Tasks: []common.StagingTask{{
			ID:            "tsk-1",
			ModelID:       "mdl-1",
			Status:        common.StagingTaskStatusRunning,
			LogStreamName: "mdl-1-001",
		}},
	}

	r.StartModelStagingWatch()
	r.UpdateModelStagingWatch(queue, map[string]string{"mdl-1": "demo"})

	out := buf.String()
	if !strings.Contains(out, "CloudWatch (task):") {
		t.Fatalf("expected task CloudWatch link in verbose output:\n%s", out)
	}
	if !strings.Contains(out, "console.aws.amazon.com/cloudwatch") {
		t.Fatalf("expected console URL:\n%s", out)
	}
}

func TestModelStagingWatch_NonVerboseOmitsCloudWatchLink(t *testing.T) {
	r, buf := testRenderer(false)
	r.WithAWSRegion("us-west-2")

	queue := &common.StagingQueue{
		Worker: &common.StagingWorkerSnapshot{InstanceID: "i-worker", Status: common.StagingWorkerStatusRunning},
		Tasks: []common.StagingTask{{
			ID:      "tsk-1",
			ModelID: "mdl-1",
			Status:  common.StagingTaskStatusRunning,
		}},
	}

	r.StartModelStagingWatch()
	r.UpdateModelStagingWatch(queue, map[string]string{"mdl-1": "demo"})

	if strings.Contains(buf.String(), "console.aws.amazon.com/cloudwatch") {
		t.Fatalf("non-verbose deploy must not print CloudWatch links:\n%s", buf.String())
	}
}

func TestOnStagingPartialFailure_PrintsCloudWatchLink(t *testing.T) {
	r, buf := testRenderer(false)
	r.WithAWSRegion("us-east-1")

	queue := &common.StagingQueue{
		Worker: &common.StagingWorkerSnapshot{
			LogGroupName: defaults.CloudWatchModelStagingLogGroup("prj-1"),
		},
		Tasks: []common.StagingTask{{
			ID:            "tsk-1",
			ModelID:       "mdl-1",
			Status:        common.StagingTaskStatusFailed,
			LogStreamName: "mdl-1-001",
			Error:         &common.StagingError{Message: "download failed"},
		}},
	}

	r.OnStagingPartialFailure(queue, map[string]string{"mdl-1": "demo"})

	out := buf.String()
	if !strings.Contains(out, "CloudWatch (task):") {
		t.Fatalf("expected CloudWatch link on partial failure:\n%s", out)
	}
}

func TestOnImageBuildPartialFailure_PrintsCloudWatchLink(t *testing.T) {
	r, buf := testRenderer(false)
	r.WithAWSRegion("us-east-1")
	exitCode := 1
	oomKilled := false

	building := []plan.Image{{Component: plan.ComponentIDName("img-1", "tiny")}}
	stateImages := []state.Image{{
		Component: state.ComponentIDName("img-1", "tiny"),
		Status:    state.ImageStatusError,
		Build: state.ImageBuild{
			Status: common.StagingTaskStatusFailed,
			Worker: &common.StagingWorkerSnapshot{
				LogGroupName:  defaults.CloudWatchImageBuildLogGroup("prj-1"),
				LogStreamName: "image-build-worker-001",
			},
			Error: &common.StagingError{
				Code:        "image_build.container_exited",
				Summary:     "Inference container exited with code 1 (OOM-killed: no)",
				Message:     "inference container stopped before becoming healthy No launch image was created.",
				Container:   &common.StagingContainerFailure{Status: "exited", ExitCode: &exitCode, OOMKilled: &oomKilled},
				Diagnostics: []string{"Container: exited; exit code: 1; OOM killed: false", "ValueError: unsupported model architecture"},
			},
		},
	}}

	r.OnImageBuildPartialFailure(stateImages, building, map[string]string{"img-1": "tiny"})

	out := buf.String()
	if !strings.Contains(out, "Image build failed") {
		t.Fatalf("missing all-failed summary:\n%s", out)
	}
	if !strings.Contains(out, "console.aws.amazon.com/cloudwatch") {
		t.Fatalf("expected CloudWatch link on image build partial failure:\n%s", out)
	}
	if strings.Count(out, "console.aws.amazon.com/cloudwatch") != 1 {
		t.Fatalf("expected one CloudWatch link:\n%s", out)
	}
	if !strings.Contains(out, "tiny (img-1): Inference container exited with code 1 (OOM-killed: no)") {
		t.Fatalf("missing compact image failure summary:\n%s", out)
	}
	for _, line := range stateImages[0].Build.Error.Diagnostics {
		if strings.Contains(out, line) {
			t.Fatalf("deploy leaked verbose worker diagnostic %q:\n%s", line, out)
		}
	}
	if !strings.Contains(out, "Run `lvx staging -v` for captured diagnostics") {
		t.Fatalf("missing verbose staging hint:\n%s", out)
	}
}

func TestImageBuildFailureSummaryIsNotRepeatedAfterWatchEvent(t *testing.T) {
	r, buf := testRenderer(false)
	r.WithAWSRegion("us-east-1")
	const id = "img-trial001"
	building := []plan.Image{{Component: plan.ComponentIDName(id, "tiny")}}
	stateImages := []state.Image{{
		Component: state.ComponentIDName(id, "tiny"),
		Status:    state.ImageStatusBuilding,
		Build: state.ImageBuild{
			Status: common.StagingTaskStatusRunning,
			Worker: &common.StagingWorkerSnapshot{
				LogGroupName:  defaults.CloudWatchImageBuildLogGroup("prj-1"),
				LogStreamName: "image-build-worker-001",
			},
		},
	}}

	r.StartImageBuildWatch(false)
	r.UpdateImageBuildWatch(stateImages, building, nil)
	stateImages[0].Status = state.ImageStatusError
	stateImages[0].Build.Status = common.StagingTaskStatusFailed
	stateImages[0].Build.Error = &common.StagingError{
		Summary:     "Inference container exited with code 1 (OOM-killed: no)",
		Message:     "inference container stopped before becoming healthy",
		Diagnostics: []string{"raw traceback"},
	}
	r.UpdateImageBuildWatch(stateImages, building, nil)
	r.EndImageBuildWatchFailed()
	r.OnImageBuildPartialFailure(stateImages, building, map[string]string{id: "tiny"})

	out := buf.String()
	if got := strings.Count(out, "Inference container exited with code 1 (OOM-killed: no)"); got != 1 {
		t.Fatalf("got %d summaries, want one:\n%s", got, out)
	}
	if got := strings.Count(out, "console.aws.amazon.com/cloudwatch"); got != 1 {
		t.Fatalf("got %d CloudWatch links, want one:\n%s", got, out)
	}
	if got := strings.Count(out, "lvx image diagnose "+id); got != 1 {
		t.Fatalf("got %d diagnosis hints, want one:\n%s", got, out)
	}
	if strings.Contains(out, "raw traceback") {
		t.Fatalf("deploy leaked verbose diagnostic:\n%s", out)
	}
}

func TestImageBuildFailureGolden(t *testing.T) {
	r, buf := testRenderer(false)
	const id = "img-xvftw3r3"
	img := plan.Image{Component: plan.ComponentIDName(id, "recovery-trial"), InstanceType: "g6.2xlarge",
		Inference: plan.ImageInference{RuntimeArgs: map[string]string{"max-model-len": "8192"}}, Resolved: &plan.ImageResolution{
			Model:   plan.ImageModelSnapshot{Ref: "Qwen/Qwen3.5-9B"},
			Runtime: plan.ImageRuntimeSnapshot{Type: plan.RuntimeTypeVLLM, Tag: "v0.34.0"},
		}}
	si := state.Image{Component: state.ComponentIDName(id, img.Name), Status: state.ImageStatusError, Build: state.ImageBuild{
		Status: common.StagingTaskStatusFailed, Error: &common.StagingError{
			Summary:     "Inference container exited with code 1 (OOM-killed: no)",
			Message:     "inference container stopped before becoming healthy\nCloudWatch logs: <attempt link>",
			Diagnostics: []string{"ValueError: max_num_seqs (256) exceeds available Mamba cache blocks (241)."},
		},
	}}
	r.OnImageBuildPartialFailure([]state.Image{si}, []plan.Image{img}, nil)
	clioutput.AssertDocumentInvariants(t, "image_build_failed", buf.String())
	clioutput.AssertGolden(t, "image_build_failed", buf.String())
}

func TestImageBuildFailureMultipleWatchedImages(t *testing.T) {
	r, buf := testRenderer(false)
	var planned []plan.Image
	var observed []state.Image
	for _, name := range []string{"first", "second"} {
		id := "img-" + name
		planned = append(planned, plan.Image{
			Component: plan.ComponentIDName(id, name),
			Resolved:  &plan.ImageResolution{},
			Inference: plan.ImageInference{RuntimeArgs: map[string]string{"max-model-len": "8192"}},
		})
		observed = append(observed, state.Image{
			Component: state.ComponentIDName(id, name),
			Status:    state.ImageStatusError,
			Build: state.ImageBuild{
				Status: common.StagingTaskStatusFailed,
				Error: &common.StagingError{
					Summary:     "worker stopped for " + name,
					Message:     "not enough KV cache\nCloudWatch logs: " + name,
					Diagnostics: []string{"private traceback"},
				},
			},
		})
	}
	r.StartImageBuildWatch(false)
	r.UpdateImageBuildWatch(observed, planned, nil)
	r.EndImageBuildWatchFailed()
	r.OnImageBuildPartialFailure(observed, planned, nil)
	out := buf.String()
	_, followup, found := strings.Cut(out, "All image build tasks failed")
	if !found || strings.Contains(out, "private traceback") || strings.Count(out, "for captured diagnostics") != 1 {
		t.Fatal(out)
	}
	for _, img := range planned {
		for _, line := range []string{"CloudWatch logs: " + img.Name, "worker stopped for " + img.Name, "lvx image edit " + img.ID + " --runtime-arg max-model-len=4096"} {
			if strings.Count(out, line) != 1 {
				t.Fatalf("expected %q once:\n%s", line, out)
			}
		}
		_, after, ok := strings.Cut(followup, img.Name+" ("+img.ID+")")
		if !ok {
			t.Fatal(followup)
		}
		_, followup, ok = strings.Cut(after, "lvx image edit "+img.ID)
		if !ok {
			t.Fatal(after)
		}
	}
}
