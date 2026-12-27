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

package service

import (
	"os/exec"
	"strings"
	"testing"

	"lvx-deploy/internal/defaults"
	"lvx-deploy/internal/types"
)

func TestRenderCreateLTUserData(t *testing.T) {
	ud, err := renderCreateLTUserData(createLTUserDataVars{
		BootMarker:        serviceBootMarker,
		Region:            "us-west-2",
		ServiceID:         "srv-1",
		Bucket:            "lvx-bucket",
		ProjectID:         "prj-1",
		TargetGroupARN:    "arn:aws:elasticloadbalancing:region:account:targetgroup/example/id",
		LogGroup:          defaults.CloudWatchServiceLogGroup("prj-1", "srv-1"),
		Listen:            ":8080",
		Upstream:          "http://127.0.0.1:8000",
		ContainerLauncher: serviceContainerLauncher,
		RetentionDays:     defaults.CloudWatchServiceLogRetentionDays,
	})
	if err != nil {
		t.Fatalf("renderCreateLTUserData: %v", err)
	}
	if !strings.HasPrefix(ud, "#!/bin/bash") {
		t.Fatal("expected bash shebang")
	}
	if len(ud) > 16*1024 {
		t.Fatalf("EC2 user-data exceeds 16 KiB: %d bytes", len(ud))
	}
	if !strings.Contains(ud, "LVX_SCALING_TELEMETRY=1") || !strings.Contains(ud, "LVX_TARGET_GROUP_ARN=${LVX_TARGET_GROUP_ARN}") || !strings.Contains(ud, "targetgroup/example/id") {
		t.Fatal("user data must configure the service target group for scaling telemetry")
	}
	if !strings.Contains(ud, "docker inspect -f '{{.Id}}'") {
		t.Fatal("expected docker inspect Go template format string")
	}
	if !strings.Contains(ud, `"retention_in_days": 7`) {
		t.Fatalf("expected retention %d in CW config", defaults.CloudWatchServiceLogRetentionDays)
	}
	if strings.Contains(ud, "tensor-parallel") || strings.Contains(ud, "LVX_TENSOR_PARALLEL") {
		t.Fatal("v0.1 userdata must leave the baked vLLM command unchanged")
	}
}

func TestRenderCreateLTUserData_BashSyntax(t *testing.T) {
	ud := renderTestUserData(t)
	cmd := exec.Command("bash", "-n")
	cmd.Stdin = strings.NewReader(ud)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("bash -n: %v\n%s", err, out)
	}
}

func renderTestUserData(t *testing.T) string {
	t.Helper()
	ud, err := renderCreateLTUserData(createLTUserDataVars{
		BootMarker:        serviceBootMarker,
		Region:            "us-west-2",
		ServiceID:         "srv-1",
		Bucket:            "lvx-bucket",
		ProjectID:         "prj-1",
		LogGroup:          defaults.CloudWatchServiceLogGroup("prj-1", "srv-1"),
		UsageLogGroup:     defaults.CloudWatchServiceUsageLogGroup("prj-1", "srv-1"),
		Listen:            ":8080",
		Upstream:          "http://127.0.0.1:8000",
		ContainerLauncher: serviceContainerLauncher,
		RetentionDays:     defaults.CloudWatchServiceLogRetentionDays,
	})
	if err != nil {
		t.Fatalf("renderCreateLTUserData: %v", err)
	}
	return ud
}

func TestRenderCreateLTUserData_UsageLogPipeline(t *testing.T) {
	ud := renderTestUserData(t)
	usageGroup := defaults.CloudWatchServiceUsageLogGroup("prj-1", "srv-1")

	for _, want := range []string{
		"LVX_TRUST_PROXY=1",
		"export LVX_USAGE_LOG_GROUP='" + usageGroup + "'",
		"StandardOutput=append:/var/log/lvx/usage.jsonl",
		// stderr must stay on the journal so operational logs never mix into the usage file.
		"StandardError=journal",
		"/etc/logrotate.d/lvx-usage",
		"copytruncate",
		`"file_path": "/var/log/lvx/usage.jsonl"`,
		`"log_group_name": "${LVX_USAGE_LOG_GROUP}"`,
		`"log_stream_name": "{instance_id}-usage"`,
		`"timestamp_format": "%Y-%m-%dT%H:%M:%S.%fZ"`,
	} {
		if !strings.Contains(ud, want) {
			t.Errorf("user data missing %q", want)
		}
	}
}

func TestRenderCreateLTUserData_RecreatesContainerAfterGPUPreflight(t *testing.T) {
	ud := renderTestUserData(t)

	for _, want := range []string{
		`BAKED_CONTAINER_IMAGE=$(docker inspect -f '{{.Config.Image}}' lvx-srv)`,
		`GPU_PREFLIGHT_CODE='import torch; assert torch.cuda.is_available()`,
		`boot_probe docker run --rm --name lvx-gpu-preflight --gpus all --entrypoint /usr/bin/python3 "$BAKED_CONTAINER_IMAGE" -c "$GPU_PREFLIGHT_CODE"`,
		`boot_probe docker run --rm --name lvx-cli-preflight --gpus all --entrypoint /usr/local/bin/vllm "$BAKED_CONTAINER_IMAGE" serve --help`,
		`if [[ -x '` + serviceContainerLauncher + `' ]]`,
		"docker rm -f lvx-srv",
		`'` + serviceContainerLauncher + `'`,
		"PyTorch CUDA preflight did not become ready",
		"LVX service boot: PyTorch CUDA preflight passed",
		"vLLM CUDA CLI preflight did not become ready",
		"LVX service boot: vLLM CUDA CLI preflight passed",
		"LVX service boot: starting inference with controlled retries",
		`sed 's/--restart always/--restart no/'`,
		"LVX service boot: inference healthy with zero Docker restarts",
	} {
		if !strings.Contains(ud, want) {
			t.Errorf("user data missing %q", want)
		}
	}

	preflight := strings.Index(ud, "boot_probe docker run --rm --name lvx-gpu-preflight --gpus all --entrypoint /usr/bin/python3")
	vllmPreflight := strings.Index(ud, "boot_probe docker run --rm --name lvx-cli-preflight --gpus all --entrypoint /usr/local/bin/vllm")
	storage := strings.Index(ud, `"$REMAINING" python3 - '/opt/lvx/model'`)
	controlledLauncher := strings.Index(ud, "sed 's/--restart always/--restart no/'")
	remove := strings.Index(ud, "docker rm -f lvx-srv")
	health := strings.Index(ud, "curl --connect-timeout 1 --max-time 2 -fsS http://127.0.0.1:8000/health")
	restartAlways := strings.Index(ud, "docker update --restart=always lvx-srv")
	if preflight < 0 || vllmPreflight < 0 || storage < 0 || controlledLauncher < 0 || remove < 0 || health < 0 || restartAlways < 0 || preflight > vllmPreflight || vllmPreflight > storage || storage > controlledLauncher || controlledLauncher > remove || remove > health || health > restartAlways {
		t.Fatalf("expected preflights, controlled launcher, health wait, then restart policy promotion (torch=%d vllm=%d controlled=%d remove=%d health=%d restart=%d)", preflight, vllmPreflight, controlledLauncher, remove, health, restartAlways)
	}
}

func TestRenderCreateLTUserData_UsageLogDirExistsBeforeSidecarStarts(t *testing.T) {
	ud := renderTestUserData(t)
	mkdir := strings.Index(ud, "install -d -m 0750 /var/log/lvx")
	start := strings.Index(ud, "systemctl enable --now lvx-auth")
	if mkdir < 0 || start < 0 || mkdir > start {
		t.Fatalf("usage log directory must be created before lvx-auth starts (mkdir=%d start=%d)", mkdir, start)
	}
	// Created before `umask 077` so the CloudWatch agent's expectations about the
	// file mode do not depend on the auth.env umask.
	if umask := strings.Index(ud, "umask 077"); umask < mkdir {
		t.Fatalf("usage log dir must be created before umask 077 (mkdir=%d umask=%d)", mkdir, umask)
	}
}

func TestRenderCreateLTUserData_UsageLogGroupRetentionIsNotAgentManaged(t *testing.T) {
	ud := renderTestUserData(t)
	_, usageEntry, ok := strings.Cut(ud, `"file_path": "/var/log/lvx/usage.jsonl"`)
	if !ok {
		t.Fatal("missing usage log entry")
	}
	usageEntry, _, _ = strings.Cut(usageEntry, "}")
	if strings.Contains(usageEntry, "retention_in_days") {
		t.Fatalf("the deployer owns usage log retention; agent config must not set it:\n%s", usageEntry)
	}
}

func TestRenderCreateLTUserData_IndependentOfUsageLoggingToggle(t *testing.T) {
	// Enabling/disabling usage logging or changing retention rides the auth manifest and
	// the deployer, so the instance user data (and launch template) must not change.
	a := NewDeployer(fakeProvider{}, types.Service{ID: "srv-1", Plan: types.ServiceConfig{Logging: enabledLogging(7)}}, nil)
	b := NewDeployer(fakeProvider{}, types.Service{ID: "srv-1", Plan: types.ServiceConfig{Logging: disabledLogging(90)}}, nil)
	for _, d := range []*Deployer{a, b} {
		d.state.Region = "us-west-2"
	}
	udA, err := a.buildImageUserData()
	if err != nil {
		t.Fatal(err)
	}
	udB, err := b.buildImageUserData()
	if err != nil {
		t.Fatal(err)
	}
	if udA != udB {
		t.Fatal("user data must not depend on logging.usage settings")
	}
}
