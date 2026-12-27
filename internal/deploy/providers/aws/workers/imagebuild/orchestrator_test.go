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

package imagebuild

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"lvx-deploy/internal/deploy"
	"lvx-deploy/internal/deploy/providers/aws/workers/shared"
	"lvx-deploy/internal/types"
	"lvx-deploy/internal/types/common"
	"lvx-deploy/internal/types/plan"
	"lvx-deploy/internal/types/state"
)

func TestImageBuilderWatchAndLaunchFailure(t *testing.T) {
	for _, launch := range []bool{false, true} {
		t.Run(map[bool]string{false: "watch only", true: "launch failure"}[launch], func(t *testing.T) {
			task := &common.StagingTask{ID: "tsk-test", ImageID: "img-test", Status: common.StagingTaskStatusQueued}
			writes, launches := 0, 0
			d := Dependencies{Project: &types.Project{ID: "prj-test"}, Region: func() string { return "us-west-2" }, S3Client: func(string) shared.S3API { return nil }, EC2Client: func(string) EC2API { return nil },
				EnsureAuth: func(context.Context, shared.S3API, string, []string, *deploy.LvxAuthUploadHooks) (deploy.LvxAuthBinaryResult, error) {
					return deploy.LvxAuthBinaryResult{}, nil
				},
				EnsureCacheRule: func(context.Context, string, bool) error { return nil }, RegistryURI: func(string) (string, error) { return "registry", nil },
				FilterImages: func(_ context.Context, _ EC2API, images []plan.Image, _ []state.Model, _ []state.Image) ([]plan.Image, error) {
					return images, nil
				},
				ReadTask: func(context.Context, shared.S3QueueAPI, string, string) (*common.StagingTask, error) {
					return task, nil
				}, WriteTask: func(context.Context, shared.S3QueueAPI, string, string, *common.StagingTask) error {
					writes++
					return nil
				},
				PromoteTask: func(context.Context, EC2API, *common.StagingTask) (bool, error) { return false, nil }, WorkerGraceActive: func(time.Time, *common.StagingWorkerSnapshot) bool { return false },
				FindLiveWorker: func(context.Context, string, string) (string, error) { return "", nil }, ReconcileWorker: func(context.Context, shared.S3API, string, string, string, *common.StagingWorkerSnapshot, *common.StagingTask, time.Time) (bool, error) {
					return false, nil
				},
				DockerHubRequiredError: func() error { return errors.New("docker secret required") }, HuggingFaceSecretARN: func() string { return "" },
				LaunchWorker: func(context.Context, string, string, string, string, string, string, *state.WorkerInfra, *common.StagingTask) (string, string, string, *state.WorkerInfra, error) {
					launches++
					return "", "", "", &state.WorkerInfra{IAMRoleName: "shared-build", InstanceProfileName: "shared-build", SGID: "sg-worker"}, errors.New("launch failed")
				},
				MarkLaunchFailed: func(task *common.StagingTask, err error, now time.Time) {
					task.Status = common.StagingTaskStatusFailed
					task.Error = &common.StagingError{Message: err.Error()}
					task.UpdatedAt = &now
				},
			}
			images := []plan.Image{{Component: plan.ComponentID("img-test"), ModelID: "mdl-test", InstanceType: "g5.xlarge", Resolved: &plan.ImageResolution{Architecture: "x86_64"}}}
			result, infra, err := New(d).EnsureImageBuilds(t.Context(), "bucket", "subnet", "secret", images, nil, nil, nil, &deploy.ImageBuildOptions{LaunchWorkers: launch})
			if !launch {
				if err != nil || launches != 0 || writes != 0 || len(result) != 1 || result[0].Build.Status != common.StagingTaskStatusQueued {
					t.Fatalf("result %#v, error %v, launches %d, writes %d", result, err, launches, writes)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), "launch failed") || launches != 1 || writes != 2 || len(result) != 1 || result[0].Status != state.ImageStatusError {
				t.Fatalf("result %#v, error %v, launches %d, writes %d", result, err, launches, writes)
			}
			if infra == nil || infra.IAMRoleName != "shared-build" || infra.InstanceProfileName != "shared-build" || infra.SGID != "sg-worker" {
				t.Fatalf("launch failure lost partial worker infrastructure: %#v", infra)
			}
		})
	}
}

func TestFailedBuildRequeuesOnlyWithCleanArtifactsAndFreshSettings(t *testing.T) {
	task := &common.StagingTask{ID: "tsk-test", ImageID: "img-test", Status: common.StagingTaskStatusFailed, Destination: common.StagingTaskDestination{AMI: &common.StagingDestinationAMI{PendingAMIID: "ami-123"}}}
	writes := 0
	d := Dependencies{
		Project: &types.Project{ID: "prj-test"}, Region: func() string { return "us-west-2" },
		S3Client: func(string) shared.S3API { return nil }, EC2Client: func(string) EC2API { return nil },
		EnsureAuth: func(context.Context, shared.S3API, string, []string, *deploy.LvxAuthUploadHooks) (deploy.LvxAuthBinaryResult, error) {
			return deploy.LvxAuthBinaryResult{}, nil
		},
		EnsureCacheRule: func(context.Context, string, bool) error { return nil }, RegistryURI: func(string) (string, error) { return "registry", nil },
		FilterImages: func(_ context.Context, _ EC2API, images []plan.Image, _ []state.Model, _ []state.Image) ([]plan.Image, error) {
			return images, nil
		},
		ReadTask: func(context.Context, shared.S3QueueAPI, string, string) (*common.StagingTask, error) {
			return task, nil
		},
		WriteTask: func(context.Context, shared.S3QueueAPI, string, string, *common.StagingTask) error {
			writes++
			return nil
		},
	}
	images := []plan.Image{{Component: plan.ComponentID("img-test"), ModelID: "mdl-test", InstanceType: "g6.2xlarge", Resolved: &plan.ImageResolution{Architecture: "x86_64"}}}
	_, _, err := New(d).EnsureImageBuilds(t.Context(), "bucket", "subnet", "secret", images, nil, nil, nil, &deploy.ImageBuildOptions{LaunchWorkers: true})
	if err == nil || !strings.Contains(err.Error(), "ami-123") || !strings.Contains(err.Error(), "lvx image delete") || writes != 0 || task.Status != common.StagingTaskStatusFailed || task.Destination.AMI.PendingAMIID != "ami-123" {
		t.Fatalf("retry must retain failed AMI and request cleanup; error=%v writes=%d task=%+v", err, writes, task)
	}
	task.Destination.AMI.PendingAMIID = ""
	task.Error = &common.StagingError{Message: "original failure"}
	task.Attempt = 2
	_, _, err = New(d).EnsureImageBuilds(t.Context(), "bucket", "subnet", "secret", images, nil, nil, nil, &deploy.ImageBuildOptions{LaunchWorkers: true})
	if err == nil || !strings.Contains(err.Error(), "refresh build task") || writes != 0 || task.Status != common.StagingTaskStatusFailed || task.Error == nil || task.Error.Message != "original failure" {
		t.Fatalf("invalid refresh discarded failure: %v %+v", err, task)
	}
	images[0].Inference = plan.ImageInference{RuntimeArgs: map[string]string{"max-num-seqs": "64", "gpu-memory-utilization": "0.85"}}
	images[0].Resolved.Inference = images[0].Inference

	images[0].Resolved.Runtime = plan.ImageRuntimeSnapshot{Type: plan.RuntimeTypeVLLM, Tag: "v0.34.0", Digest: "sha256:test", UpstreamImageRef: "docker.io/vllm/vllm-openai"}
	stop := errors.New("stop after retry write")
	d.PromoteTask = func(context.Context, EC2API, *common.StagingTask) (bool, error) { return false, stop }
	_, _, err = New(d).EnsureImageBuilds(t.Context(), "bucket", "subnet", "secret", images, nil, []state.Model{{Component: state.ComponentID("mdl-test"), Status: state.ModelStatusReady}}, nil, &deploy.ImageBuildOptions{LaunchWorkers: true})
	if !errors.Is(err, stop) || writes != 1 || task.Status != common.StagingTaskStatusQueued || task.Attempt != 2 || task.Error != nil || strings.Join(task.Destination.AMI.ContainerStartCommand, " ") != "/opt/lvx/model --gpu-memory-utilization=0.85 --max-num-seqs=64" {
		t.Fatalf("retry missed updated settings: %v %+v", err, task)
	}
}

func TestFailedTaskRetainsRegisteredAMIInImageState(t *testing.T) {
	task := &common.StagingTask{ID: "tsk-test", Status: common.StagingTaskStatusFailed, Destination: common.StagingTaskDestination{AMI: &common.StagingDestinationAMI{PendingAMIID: "ami-123"}}, Error: &common.StagingError{Message: "launch image did not become available in time"}}
	var image state.Image
	ApplyBuildTaskToImage(&image, task, "bucket", "us-east-1", time.Now().UTC())
	if image.Status != state.ImageStatusError || image.Build.Destination.AMIID != "ami-123" {
		t.Fatalf("failed task lost registered image identity: %+v", image)
	}
}

func TestPendingAMIDoesNotMarkRunningBuildReady(t *testing.T) {
	task := &common.StagingTask{Status: common.StagingTaskStatusRunning, Destination: common.StagingTaskDestination{AMI: &common.StagingDestinationAMI{PendingAMIID: "ami-pending"}}}
	var image state.Image
	ApplyBuildTaskToImage(&image, task, "bucket", "us-east-1", time.Now().UTC())
	if image.Status != state.ImageStatusBuilding || image.Build.Destination.AMIID != "ami-pending" || TaskNeedsWorker(task) {
		t.Fatalf("pending AMI must remain a running build without launching another worker: %+v", image)
	}
}

func TestWorkerRetryKeepsOnlyMatchingAttemptEvidence(t *testing.T) {
	var task *common.StagingTask
	d := Dependencies{
		Project:   &types.Project{ID: "prj-test"},
		Region:    func() string { return "us-west-2" },
		S3Client:  func(string) shared.S3API { return nil },
		EC2Client: func(string) EC2API { return nil },
		EnsureAuth: func(context.Context, shared.S3API, string, []string, *deploy.LvxAuthUploadHooks) (deploy.LvxAuthBinaryResult, error) {
			return deploy.LvxAuthBinaryResult{}, nil
		},
		EnsureCacheRule: func(context.Context, string, bool) error { return nil },
		RegistryURI:     func(string) (string, error) { return "registry", nil },
		FilterImages: func(_ context.Context, _ EC2API, images []plan.Image, _ []state.Model, _ []state.Image) ([]plan.Image, error) {
			return images, nil
		},
		ReadTask: func(context.Context, shared.S3QueueAPI, string, string) (*common.StagingTask, error) {
			return task, nil
		},
		WriteTask: func(_ context.Context, _ shared.S3QueueAPI, _, _ string, next *common.StagingTask) error {
			task = next
			return nil
		},
		PromoteTask: func(context.Context, EC2API, *common.StagingTask) (bool, error) { return false, nil },
		ReconcileWorker: func(context.Context, shared.S3API, string, string, string, *common.StagingWorkerSnapshot, *common.StagingTask, time.Time) (bool, error) {
			return false, nil
		},
		LaunchWorker: func(context.Context, string, string, string, string, string, string, *state.WorkerInfra, *common.StagingTask) (string, string, string, *state.WorkerInfra, error) {
			return "i-test", "", "", nil, nil
		},
	}
	img := plan.Image{Component: plan.ComponentID("img-test"), ModelID: "mdl-test", InstanceType: "g6.xlarge",
		Resolved: &plan.ImageResolution{
			Architecture: "x86_64", Fingerprint: "original",
			Model:   plan.ImageModelSnapshot{Source: common.ModelSource{Type: common.ModelSourceTypeHuggingFace, HuggingFace: &common.ModelSourceHuggingFace{RepoID: "org/model", Revision: "commit"}}},
			Runtime: plan.ImageRuntimeSnapshot{Type: plan.RuntimeTypeVLLM, Tag: "v0.34.0", Digest: "sha256:runtime", UpstreamImageRef: "docker.io/vllm/vllm-openai"},
		}}
	launch := func(previous []state.Image) state.Image {
		rows, _, err := New(d).EnsureImageBuilds(t.Context(), "bucket", "subnet", "secret", []plan.Image{img}, previous, []state.Model{{Component: state.ComponentID(img.ModelID), Status: state.ModelStatusReady}}, nil, nil)
		if err != nil || len(rows) != 1 {
			t.Fatalf("launch: %v %+v", err, rows)
		}
		return rows[0]
	}
	si := launch(nil)
	if si.Build.Inputs == nil || si.Build.Inputs.Attempt != 1 || si.Build.Recovery != nil {
		t.Fatalf("first attempt: %+v", si.Build)
	}
	task.Status = common.StagingTaskStatusFailed
	task.Error = &common.StagingError{Code: "image_build.container_exited", Diagnostics: []string{"Not enough Mamba cache blocks for max_num_seqs"}}
	ApplyBuildTaskToImage(&si, task, "bucket", "us-west-2", time.Now())
	si.Build.Worker = nil
	img.Resolved.Fingerprint = "retuned"
	img.Inference.RuntimeArgs = map[string]string{"max-num-seqs": "64"}
	img.Resolved.Inference = img.Inference

	si = launch([]state.Image{si})
	if task.Error != nil || si.Build.Inputs == nil || si.Build.Inputs.RuntimeArgs["max-num-seqs"] != "64" || si.Build.Recovery == nil || si.Build.Recovery.Previous.Attempt != 1 || si.Build.Recovery.Failure != "mamba_cache" {
		t.Fatalf("retry: %+v", si.Build)
	}
	task.Status = common.StagingTaskStatusFailed
	task.Error = &common.StagingError{Code: "image_build.container_exited", Diagnostics: []string{"private unknown error"}}
	ApplyBuildTaskToImage(&si, task, "bucket", "us-west-2", time.Now())
	si.Build.Worker = nil
	img.Resolved.Fingerprint = "retuned-again"
	img.Inference.RuntimeArgs = map[string]string{"gpu-memory-utilization": "0.85"}
	img.Resolved.Inference = img.Inference
	si = launch([]state.Image{si})
	if task.Error != nil || si.Build.Recovery == nil || si.Build.Recovery.Previous.Attempt != 2 || si.Build.Recovery.Failure != "unclassified_container_exit" {
		t.Fatalf("next retry kept the wrong failure: %+v", si.Build)
	}
	task.Status = common.StagingTaskStatusSucceeded
	task.Destination.AMI.AMIID = "ami-test"
	ApplyBuildTaskToImage(&si, task, "bucket", "us-west-2", time.Now())
	if si.Status != state.ImageStatusReady || si.Build.Recovery == nil {
		t.Fatalf("completion: %+v", si.Build)
	}
	task.Attempt++
	ApplyBuildTaskToImage(&si, task, "bucket", "us-west-2", time.Now())
	if si.Build.Inputs != nil || si.Build.Recovery != nil {
		t.Fatal("stale attempt evidence survived")
	}
}
