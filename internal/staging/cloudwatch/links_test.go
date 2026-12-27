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

package cloudwatch

import (
	"strings"
	"testing"

	"lvx-deploy/internal/defaults"
	"lvx-deploy/internal/types/common"
)

func TestResolveLogLinkPrefersTaskStream(t *testing.T) {
	task := &common.StagingTask{LogStreamName: "img-abc-002"}
	worker := &common.StagingWorkerSnapshot{
		LogGroupName:  defaults.CloudWatchImageBuildLogGroup("prj-test"),
		LogStreamName: "image-build-worker-001",
	}
	group, stream := ResolveLogLink(task, worker)
	if group != defaults.CloudWatchImageBuildLogGroup("prj-test") {
		t.Fatalf("group = %q", group)
	}
	if stream != "img-abc-002" {
		t.Fatalf("stream = %q", stream)
	}
}

func TestResolveLogLinkSynthesizesFromAttempt(t *testing.T) {
	task := &common.StagingTask{
		Type:    common.StagingTaskTypeModel,
		ModelID: "mdl-abc",
		Attempt: 2,
	}
	worker := &common.StagingWorkerSnapshot{
		LogGroupName: defaults.CloudWatchModelStagingLogGroup("prj-test"),
	}
	group, stream := ResolveLogLink(task, worker)
	if stream != "mdl-abc-002" {
		t.Fatalf("stream = %q", stream)
	}
	if group == "" {
		t.Fatal("expected group")
	}
}

func TestLogLinks(t *testing.T) {
	const group = "/lvx-deploy/prj/image-build"
	const link = "https://us-west-2.console.aws.amazon.com/cloudwatch/home?region=us-west-2#logsV2:log-groups/log-group/$252Flvx-deploy$252Fprj$252Fimage-build"
	if got := LogGroupDeepLink("us-west-2", group); got != link {
		t.Fatalf("group link = %q", got)
	}
	task := &common.StagingTask{Type: common.StagingTaskTypeImageBuild, ImageID: "img-abc", Attempt: 2}
	worker := &common.StagingWorkerSnapshot{LogGroupName: group, LogStreamName: "tiny-img-abc-002"}
	if got := AppendLogLinkSuffix("failed", "us-west-2", task, worker); got != "failed\nCloudWatch logs: "+link+"/log-events/tiny-img-abc-002" {
		t.Fatalf("worker stream link = %q", got)
	}
	worker.LogStreamName = ""
	if got := AppendLogLinkSuffix("failed", "us-west-2", task, worker); got != "failed\nCloudWatch logs: "+link {
		t.Fatalf("group fallback = %q", got)
	}
	if got := AppendLogLinkSuffix("failed", "", task, worker); got != "failed" {
		t.Fatalf("missing region = %q", got)
	}
	task.LogStreamName = "build/a #1+$%"
	if got := FormatLinkLabel(task, "us-west-2", group, task.LogStreamName); got != "CloudWatch (task): "+link+"/log-events/build$252Fa$2520$25231$252B$2524$2525" {
		t.Fatalf("escaped stream link = %q", got)
	}
}

func TestWorkerBootLogStream(t *testing.T) {
	got := WorkerBootLogStream("model-staging", 1)
	if got != "model-staging-worker-001" {
		t.Fatalf("got %q", got)
	}
}

func TestTaskLogStreamEmpty(t *testing.T) {
	if TaskLogStream("", 1) != "" {
		t.Fatal("expected empty stream when asset id missing")
	}
	if TaskLogStream("img-abc", 0) != "" {
		t.Fatal("expected empty stream when attempt is zero")
	}
}

func TestImageBuildLogStream(t *testing.T) {
	for _, tc := range []struct {
		name, id string
		attempt  int
		want     string
	}{
		{"tiny", "img-first123", 1, "tiny-img-first123-001"},
		{"tiny", "img-second12", 1, "tiny-img-second12-001"},
		{"tiny", "img-first123", 2, "tiny-img-first123-002"},
		{"", "img-first123", 1, "img-first123-001"},
		{"bad:name*/x", "img-first123", 1, "bad-name--x-img-first123-001"},
		{"***", "img-first123", 1, "img-first123-001"},
		{"tiny", "img-first123", 1000, "tiny-img-first123-1000"},
		{"tiny", "", 1, ""},
		{"tiny", "img-first123", 0, ""},
	} {
		if got := ImageBuildLogStream(tc.name, tc.id, tc.attempt); got != tc.want {
			t.Errorf("ImageBuildLogStream(%q, %q, %d) = %q, want %q", tc.name, tc.id, tc.attempt, got, tc.want)
		}
	}
	long := ImageBuildLogStream(strings.Repeat("n", 1000), "img-first123", 12)
	if len(long) != 512 || !strings.HasSuffix(long, "-img-first123-012") {
		t.Fatalf("long name must retain identity within 512 chars: length=%d suffix=%q", len(long), long[len(long)-20:])
	}
}

func TestAppendLogLinkSuffix(t *testing.T) {
	task := &common.StagingTask{LogStreamName: "img-abc-001"}
	worker := &common.StagingWorkerSnapshot{
		LogGroupName: defaults.CloudWatchImageBuildLogGroup("prj-test"),
	}
	msg := AppendLogLinkSuffix("pull failed", "us-west-1", task, worker)
	if !strings.HasPrefix(msg, "pull failed\nCloudWatch logs: ") {
		t.Fatalf("unexpected message: %q", msg)
	}
}
