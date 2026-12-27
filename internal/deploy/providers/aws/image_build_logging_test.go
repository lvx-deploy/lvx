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
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"lvx-deploy/internal/deploy/providers/aws/workers/imagebuild"
	"lvx-deploy/internal/deploy/providers/aws/workers/shared"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"lvx-deploy/internal/inferencepolicy"
	"lvx-deploy/internal/types/common"
	"lvx-deploy/internal/types/plan"
)

//go:embed testdata/image_build_http_error.py
var imageBuildHttpErrorScript string

//go:embed testdata/image_build_assigned_stream.py
var imageBuildAssignedStreamScript string

//go:embed testdata/image_build_reject_runtime.py
var imageBuildRejectRuntimeScript string

//go:embed testdata/image_build_container_launcher.py
var imageBuildContainerLauncherScript string

//go:embed testdata/image_build_health_diagnostics.py
var imageBuildHealthDiagnosticsScript string

//go:embed testdata/image_build_parallel_progress.py
var imageBuildParallelProgressScript string

//go:embed testdata/image_build_retain_ami.py
var imageBuildRetainAmiScript string

func TestImageBuildAttemptLogging(t *testing.T) {
	img := plan.Image{Component: plan.ComponentIDName("img-first123", "tiny")}
	task := &common.StagingTask{ImageID: img.ID, Status: common.StagingTaskStatusQueued}
	now := time.Now().UTC()
	imagebuild.StartImageBuildAttempt(task, img, now)
	if task.Attempt != 1 || task.LogStreamName != "tiny-img-first123-001" || task.Status != common.StagingTaskStatusRunning || !task.StartedAt.Equal(now) {
		t.Fatalf("incorrect initial assignment: %+v", task)
	}
	markImageBuildWorkerLaunchFailed(task, errors.New("capacity"), now)
	shared.RequeueStagingTaskForRetry(task)
	imagebuild.StartImageBuildAttempt(task, img, now.Add(time.Minute))
	if task.Attempt != 2 || task.LogStreamName != "tiny-img-first123-002" || task.Error != nil {
		t.Fatalf("retry must get a new stream: %+v", task)
	}
	// A launch must never choose a generic boot stream when no attempt was assigned.
	if _, _, _, _, err := (&Provider{}).launchImageBuildWorker(context.Background(), "", "", "", img.ID, "", "", nil, nil); err == nil {
		t.Fatal("launch accepted a missing stream assignment")
	}
}

func TestImageBuildWorkerSerializesHTTPErrorCode(t *testing.T) {
	python, err := exec.LookPath("python3")
	if err != nil {
		t.Skip("python3 is required to exercise the embedded build worker")
	}
	script := imageBuildHttpErrorScript
	cmd := exec.Command(python, "-c", script)
	cmd.Stdin = strings.NewReader(imagebuild.WorkerPython)
	cmd.Env = append(os.Environ(), "LVX_STAGING_BUCKET=test-bucket", "LVX_TASK_KEY=test-task", "LVX_REGION=us-west-2", "LVX_LOG_GROUP=test-builds")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("worker HTTP error serialization: %v\n%s", err, out)
	}
}

func TestImageBuildWorkerUsesAssignedStream(t *testing.T) {
	python, err := exec.LookPath("python3")
	if err != nil {
		t.Skip("python3 is required to exercise the embedded build worker")
	}
	var tasks []common.StagingTask
	for _, imageID := range []string{"img-first123", "img-second12"} {
		task := common.StagingTask{ImageID: imageID}
		img := plan.Image{Component: plan.ComponentIDName(imageID, "tiny")}
		imagebuild.StartImageBuildAttempt(&task, img, time.Now().UTC())
		tasks = append(tasks, task)
		if imageID == "img-first123" {
			shared.RequeueStagingTaskForRetry(&task)
			imagebuild.StartImageBuildAttempt(&task, img, time.Now().UTC())
			tasks = append(tasks, task)
		}
	}
	payload, err := json.Marshal(tasks)
	if err != nil {
		t.Fatal(err)
	}
	// Execute the real Python entry point. Only its cloud/build dependencies are
	// replaced: all structured log writes go through the production cw_log path.
	script := imageBuildAssignedStreamScript
	cmd := exec.Command(python, "-c", script, string(payload))
	cmd.Stdin = strings.NewReader(imagebuild.WorkerPython)
	cmd.Env = append(os.Environ(), "LVX_STAGING_BUCKET=test-bucket", "LVX_TASK_KEY=test-task", "LVX_REGION=us-west-2", "LVX_LOG_GROUP=test-builds")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("embedded worker logging: %v\n%s", err, out)
	}
}

func TestImageBuildWorkerRejectsNonVLLMRuntime(t *testing.T) {
	python, err := exec.LookPath("python3")
	if err != nil {
		t.Skip("python3 is required to exercise the embedded build worker")
	}
	script := imageBuildRejectRuntimeScript
	cmd := exec.Command(python, "-c", script)
	cmd.Stdin = strings.NewReader(imagebuild.WorkerPython)
	cmd.Env = append(os.Environ(), "LVX_STAGING_BUCKET=test-bucket", "LVX_TASK_KEY=test-task", "LVX_REGION=us-west-2")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("embedded worker runtime boundary: %v\n%s", err, out)
	}
}

func TestImageBuildWorkerInstallsFreshContainerLauncher(t *testing.T) {
	python, err := exec.LookPath("python3")
	if err != nil {
		t.Skip("python3 is required to exercise the embedded build worker")
	}
	script := imageBuildContainerLauncherScript
	cmd := exec.Command(python, "-c", script)
	cmd.Stdin = strings.NewReader(imagebuild.WorkerPython)
	cmd.Env = append(os.Environ(), "LVX_STAGING_BUCKET=test-bucket", "LVX_TASK_KEY=test-task", "LVX_REGION=us-west-2")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("embedded worker service launcher: %v\n%s", err, out)
	}
}

func TestImageBuildWorkerHealthDiagnostics(t *testing.T) {
	python, err := exec.LookPath("python3")
	if err != nil {
		t.Skip("python3 is required to exercise the embedded build worker")
	}
	// Exercise the worker's real health loop and failure serialization without
	// Docker, AWS, or wall-clock waits, including failures in diagnostic collection.
	script := imageBuildHealthDiagnosticsScript
	cmd := exec.Command(python, "-c", script)
	cmd.Stdin = strings.NewReader(imagebuild.WorkerPython)
	cmd.Env = append(os.Environ(), "LVX_STAGING_BUCKET=test-bucket", "LVX_TASK_KEY=test-task", "LVX_REGION=us-west-2")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("embedded worker health diagnostics: %v\n%s", err, out)
	}
	var tasks []common.StagingTask
	if err := json.Unmarshal(out, &tasks); err != nil {
		t.Fatalf("decode worker failures: %v\n%s", err, out)
	}
	if len(tasks) != 5 {
		t.Fatalf("got %d failed tasks, want 5", len(tasks))
	}
	for _, task := range tasks {
		if task.Error == nil || len(task.Error.Diagnostics) == 0 {
			t.Fatalf("worker diagnostics lost during task decoding: %+v", task)
		}
	}
	startupError := tasks[0].Error
	if got := inferencepolicy.BuildFailure(startupError); got != inferencepolicy.MambaCache {
		t.Fatalf("failure category = %q, want Mamba cache", got)
	}
	if _, _, got := inferencepolicy.MambaLimits(startupError, 0); got != 128 {
		t.Fatalf("retry suggestion = %d sequences, want 128", got)
	}
}

func TestImageBuildWorkerParallelProgress(t *testing.T) {
	python, err := exec.LookPath("python3")
	if err != nil {
		t.Skip("python3 is required to exercise the embedded build worker")
	}
	script := imageBuildParallelProgressScript
	cmd := exec.Command(python, "-c", script)
	cmd.Stdin = strings.NewReader(imagebuild.WorkerPython)
	cmd.Env = append(os.Environ(), "LVX_STAGING_BUCKET=test-bucket", "LVX_TASK_KEY=test-task", "LVX_REGION=us-west-2")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("embedded worker parallel progress: %v\n%s", err, out)
	}
	var progress []common.StagingProgress
	if err := json.Unmarshal(out, &progress); err != nil {
		t.Fatalf("decode worker progress: %v\n%s", err, out)
	}
	if len(progress) != 5 || len(progress[0].Checklist) == 0 {
		t.Fatalf("missing observed checklist states: %+v", progress)
	}
}

func TestImageBuildWorkerRetainsRegisteredAMIOnFailure(t *testing.T) {
	python, err := exec.LookPath("python3")
	if err != nil {
		t.Skip("python3 is required to exercise the embedded build worker")
	}
	script := imageBuildRetainAmiScript
	cmd := exec.Command(python, "-c", script)
	cmd.Stdin = strings.NewReader(imagebuild.WorkerPython)
	cmd.Env = append(os.Environ(), "LVX_STAGING_BUCKET=test-bucket", "LVX_TASK_KEY=test-task", "LVX_REGION=us-west-2", "LVX_LOG_GROUP=test-builds")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("registered AMI preservation: %v\n%s", err, out)
	}
}
