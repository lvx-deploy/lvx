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

package clioutput

import (
	"strings"
	"testing"

	"lvx-deploy/internal/types/common"
	"lvx-deploy/internal/types/plan"
	"lvx-deploy/internal/types/state"
)

func TestImageBuildAdvice(t *testing.T) {
	img := plan.Image{Component: plan.ComponentID("img-tune"), Resolved: &plan.ImageResolution{}, Inference: plan.ImageInference{RuntimeArgs: map[string]string{"max-model-len": "8192", "max-num-seqs": "128"}}}
	si := state.Image{Component: state.ComponentID(img.ID), Status: state.ImageStatusError, Build: state.ImageBuild{Status: common.StagingTaskStatusFailed}}
	for _, tc := range []struct{ log, code, want string }{
		{"Mamba cache blocks insufficient for max_num_seqs", "", "lvx image edit img-tune --runtime-arg max-num-seqs=64"},
		{"The model's max seq len is larger than the maximum number of tokens that can be stored in KV cache", "", "--runtime-arg max-model-len=4096"},
		{"CUDA out of memory", "", "GPU memory"},
		{"Free memory on device is less than desired GPU memory utilization", "", "--runtime-arg gpu-memory-utilization="},
		{"", "image_build.container_oom", "host RAM"},
		{"unsupported model architecture", "", "pinned vLLM"},
		{"unrelated failure", "", "Check the build logs"},
	} {
		si.Build.Error = &common.StagingError{Code: tc.code, Diagnostics: []string{tc.log + " private-data"}}
		got := FormatImageBuildFailure(nil, ImageBuildFailureView{Image: &img, State: si})
		if !strings.Contains(got, tc.want) || strings.Contains(got, "private-data") {
			t.Fatalf("%+v: %s", tc, got)
		}
	}
	si.Build.Error = &common.StagingError{Message: "not enough KV cache"}
	si.Build.Destination.AMIID = "ami-test"
	if got := FormatImageBuildFailure(nil, ImageBuildFailureView{Image: &img, State: si}); !strings.Contains(got, "cleanup") || strings.Contains(got, "image edit") {
		t.Fatal(got)
	}
}

func TestUnclassifiedImageBuildDiagnosisHint(t *testing.T) {
	si := state.Image{Component: state.ComponentID("img-trial001"), Status: state.ImageStatusError,
		Build: state.ImageBuild{Status: common.StagingTaskStatusFailed, Error: &common.StagingError{Code: "image_build.container_exited"}}}
	for _, verbose := range []bool{false, true} {
		for _, deploy := range []bool{false, true} {
			view := ImageBuildFailureView{State: si, Verbose: verbose, Deploy: deploy}
			got := FormatImageBuildFailure(nil, view)
			if strings.Count(got, "lvx image diagnose img-trial001") != 1 || !strings.Contains(got, "Check the build logs") {
				t.Fatal(got)
			}
			view.State.Build.Destination.AMIID = "ami-retained"
			got = FormatImageBuildFailure(nil, view)
			if strings.Contains(got, "lvx image diagnose") || !strings.Contains(got, "Build artifacts remain") {
				t.Fatal(got)
			}
			view.State = si
			view.State.ID = "img-trial;foo"
			if got := FormatImageBuildFailure(nil, view); strings.Contains(got, "lvx image diagnose") {
				t.Fatal(got)
			}
		}
	}
}

func TestImageBuildAdviceInfersDefaultOnlyFromMambaCounts(t *testing.T) {
	img := plan.Image{Component: plan.ComponentID("img-trial"), Resolved: &plan.ImageResolution{}}
	si := state.Image{Component: state.ComponentID("img-trial"), Status: state.ImageStatusError, Build: state.ImageBuild{Status: common.StagingTaskStatusFailed}}
	for _, tc := range []struct{ line, want string }{
		{"ValueError: max_num_seqs (256) exceeds available Mamba cache blocks (238). private-data", "128"},
		{"max_num_seqs (256) exceeds available Mamba cache blocks (50). private-data", "50"},
		{"max_num_seqs (256) exceeds available Mamba cache blocks (0).", ""},
		{"max_num_seqs (128) exceeds available Mamba cache blocks (238).", ""},
		{"max_num_seqs (256; private-data) exceeds available Mamba cache blocks (238).", ""},
		{"Mamba cache blocks insufficient for max_num_seqs, unrelated 256", ""},
	} {
		si.Build.Error = &common.StagingError{Diagnostics: []string{tc.line}}
		advice := FormatImageBuildFailure(nil, ImageBuildFailureView{Image: &img, State: si})
		if strings.Contains(advice, "private-data") || strings.Contains(advice, "lvx image edit") != (tc.want != "") ||
			tc.want != "" && !strings.Contains(advice, "lvx image edit img-trial --runtime-arg max-num-seqs="+tc.want+"\n") {
			t.Fatalf("unexpected advice: %s", advice)
		}
	}
}

func TestImageBuildFailureWithholdsUnsafeRetries(t *testing.T) {
	for _, tc := range []struct {
		name, want string
		change     func(*ImageBuildFailureView)
	}{
		{"running", "worker to stop", func(v *ImageBuildFailureView) {
			v.State.Build.Worker = &common.StagingWorkerSnapshot{InstanceID: "i-live", Status: common.StagingWorkerStatusRunning}
		}},
		{"snapshot", "cleanup", func(v *ImageBuildFailureView) { v.State.Build.Destination.RootSnapshotIDs = []string{"snap-left"} }},
		{"launch image", "cleanup", func(v *ImageBuildFailureView) { v.State.Build.Destination.AMIID = "ami-retained" }},
		{"different image", "plan has changed", func(v *ImageBuildFailureView) { v.Image.ID = "img-other" }},
		{"changed fingerprint", "plan has changed", func(v *ImageBuildFailureView) { v.State.Build.Destination.Fingerprint = "previous" }},
		{"changed hardware", "plan has changed", func(v *ImageBuildFailureView) { v.Image.InstanceType = "g6e.2xlarge" }},
		{"changed limit", "plan has changed", func(v *ImageBuildFailureView) {
			v.Image.Inference.RuntimeArgs = map[string]string{"max-model-len": "1024"}
		}},
		{"delete intent", "Deletion is pending", func(v *ImageBuildFailureView) { v.Image.OnDeploy = common.ActionDelete }},
		{"deleting", "Deletion is pending", func(v *ImageBuildFailureView) {
			v.State.AWS = &state.ImageAWS{DeployJournal: &state.AWSDeployJournal{Operation: state.OperationDelete}}
		}},
		{"missing plan", "before editing", func(v *ImageBuildFailureView) { v.Image = nil }},
		{"unknown", "Next steps", func(v *ImageBuildFailureView) {
			v.State.Build.Error = &common.StagingError{Message: "something else failed"}
		}},
		{"unsupported", "new image", func(v *ImageBuildFailureView) {
			v.State.Build.Error = &common.StagingError{Message: "unsupported model architecture"}
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			v := ImageBuildFailureView{
				Image: &plan.Image{Component: plan.ComponentID("img-test"), InstanceType: "g6.2xlarge", Inference: plan.ImageInference{RuntimeArgs: map[string]string{"max-model-len": "8192"}}, Resolved: &plan.ImageResolution{Fingerprint: "attempt"}},
				State: state.Image{Component: state.ComponentID("img-test"), Status: state.ImageStatusError, Build: state.ImageBuild{
					Inputs: &state.ImageBuildInputs{Fingerprint: "attempt", InstanceType: "g6.2xlarge", RuntimeArgs: map[string]string{"max-model-len": "8192"}},
					Status: common.StagingTaskStatusFailed, Error: &common.StagingError{Message: "not enough KV cache"},
				}},
			}
			tc.change(&v)
			for _, mode := range []string{"compact", "verbose", "deploy"} {
				v.Verbose = mode == "verbose"
				v.Deploy = mode == "deploy"
				got := FormatImageBuildFailure(nil, v)
				if !strings.Contains(got, tc.want) || strings.Contains(got, "lvx image edit") || strings.Contains(got, "lvx deploy") ||
					strings.Contains(got, "g6e.2xlarge") || strings.Contains(got, "max-model-len=1024") {
					t.Fatalf("%s:\n%s", mode, got)
				}
				if v.Verbose && (!strings.Contains(got, "max-model-len=8192") || !strings.Contains(got, "g6.2xlarge")) {
					t.Fatal(got)
				}
			}
		})
	}
}

func TestImageBuildFailurePreservesDiagnostics(t *testing.T) {
	const link = "CloudWatch logs: <attempt link>"
	e := &common.StagingError{Message: "worker failed\n" + link, Diagnostics: []string{
		"Container: exited; exit code: 137; OOM killed: true",
		"Docker error: example", "Last health check: example", link,
		"Recent container logs (last 20 lines):", "same line", "same line", "Container: from a log",
	}}
	v := ImageBuildFailureView{Verbose: true, State: state.Image{Status: state.ImageStatusError, Build: state.ImageBuild{Error: e, Destination: state.ImageDestination{AMIID: "ami-123"}}}}
	got := FormatImageBuildFailure(nil, v)
	for _, text := range []string{link, "ami-123", "Container: exited; exit code: 137; OOM killed: true", "Docker error: example", "Last health check: example", "Container: from a log"} {
		if strings.Count(got, text) != 1 {
			t.Fatalf("expected %q once:\n%s", text, got)
		}
	}
	if strings.Count(got, "same line") != 2 || strings.Contains(got, "Not created") {
		t.Fatal(got)
	}
	v.Verbose = false
	if got := FormatImageBuildFailure(nil, v); strings.Count(got, link) != 1 || strings.Contains(got, "same line") {
		t.Fatal(got)
	}
}
