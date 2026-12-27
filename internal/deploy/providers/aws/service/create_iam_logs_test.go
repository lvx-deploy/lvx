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
	"strings"
	"testing"

	"lvx-deploy/internal/defaults"
	"lvx-deploy/internal/types"
	"lvx-deploy/internal/types/state"
)

func TestBuildServiceCloudWatchLogsPolicy(t *testing.T) {
	doc := buildServiceCloudWatchLogsPolicy("prj-1", "srv-1")
	wantGroup := defaults.CloudWatchServiceLogGroup("prj-1", "srv-1")
	if !strings.Contains(doc, wantGroup) {
		t.Fatalf("policy missing log group %q: %s", wantGroup, doc)
	}
	for _, action := range []string{
		"logs:CreateLogGroup",
		"logs:CreateLogStream",
		"logs:PutLogEvents",
		"logs:DescribeLogStreams",
	} {
		if !strings.Contains(doc, action) {
			t.Fatalf("policy missing action %q", action)
		}
	}
}

func TestBuildImageUserData_IncludesCloudWatch(t *testing.T) {
	d := &Deployer{
		provider: fakeProvider{},
		service: types.Service{
			ID: "srv-1",
			BoundImage: types.BoundImageSnapshot{
				// Stale build-time model path must not be executed as a shell command.
				LaunchCommand: "/opt/stale-build-model-path",
			},
		},
		state: &ServiceDeploymentState{Region: "us-west-2"},
	}
	ud, err := d.buildImageUserData()
	if err != nil {
		t.Fatalf("buildImageUserData: %v", err)
	}
	if !strings.Contains(ud, "LVX_LOG_GROUP=") {
		t.Fatal("userdata missing LVX_LOG_GROUP")
	}
	if !strings.Contains(ud, "LVX_SERVICE_ID=") || !strings.Contains(ud, "srv-1") {
		t.Fatal("userdata missing LVX_SERVICE_ID")
	}
	if !strings.Contains(ud, "LVX_BUCKET=") || !strings.Contains(ud, "lvx-test-bucket") {
		t.Fatal("userdata missing LVX_BUCKET")
	}
	if !strings.Contains(ud, "LVX_PROJECT_ID=") || !strings.Contains(ud, "prj-test") {
		t.Fatal("userdata missing LVX_PROJECT_ID")
	}
	wantGroup := defaults.CloudWatchServiceLogGroup("prj-test", "srv-1")
	if !strings.Contains(ud, wantGroup) {
		t.Fatalf("userdata missing service log group %q", wantGroup)
	}
	if !strings.Contains(ud, "amazon-cloudwatch-agent") {
		t.Fatal("userdata missing cloudwatch agent setup")
	}
	if !strings.Contains(ud, serviceContainerLauncher) {
		t.Fatal("userdata missing service boot command")
	}
	if !strings.Contains(ud, serviceBootMarker) {
		t.Fatal("userdata missing boot revision marker")
	}
	if strings.Contains(ud, "rm -rf /root/.cache/vllm") {
		t.Fatal("userdata must not cold-start vLLM merely to clear its build-time cache")
	}
	if !strings.Contains(ud, "nvidia-smi") {
		t.Fatal("userdata missing GPU readiness wait")
	}
	if !strings.Contains(ud, "docker stop lvx-srv") {
		t.Fatal("userdata must stop lvx-srv before GPU wait to avoid early auto-start")
	}
	if !strings.Contains(ud, "boot_probe docker run --rm --name lvx-gpu-preflight --gpus all --entrypoint /usr/bin/python3") || !strings.Contains(ud, "torch.cuda.is_available()") {
		t.Fatal("userdata missing PyTorch CUDA readiness check")
	}
	if !strings.Contains(ud, "boot_probe docker run --rm --name lvx-cli-preflight --gpus all --entrypoint /usr/local/bin/vllm") || !strings.Contains(ud, "serve --help") {
		t.Fatal("userdata missing vLLM CLI device readiness check")
	}
	if !strings.Contains(ud, "--restart no") || !strings.Contains(ud, "inference healthy with zero Docker restarts") {
		t.Fatal("userdata missing controlled zero-restart inference startup")
	}
	if !strings.Contains(ud, serviceContainerLauncher) || !strings.Contains(ud, "docker rm -f lvx-srv") {
		t.Fatal("userdata must recreate lvx-srv from the baked launcher")
	}
	if strings.Contains(ud, "docker restart lvx-srv") {
		t.Fatal("userdata must start the baked container once after GPU readiness")
	}
	if strings.Contains(ud, d.service.BoundImage.LaunchCommand) {
		t.Fatal("userdata must not execute the model path as a shell command")
	}
}

func TestBuildServiceAuthAccessPolicy(t *testing.T) {
	doc := buildServiceAuthAccessPolicy("lvx-bucket", "prj-1", "srv-1")
	wantObject := "arn:aws:s3:::lvx-bucket/" + defaults.ServiceAuthManifestKey("srv-1")
	if !strings.Contains(doc, wantObject) {
		t.Fatalf("policy missing S3 object %q: %s", wantObject, doc)
	}
	if !strings.Contains(doc, `"s3:GetObject"`) {
		t.Fatal("policy missing s3:GetObject")
	}
	if strings.Contains(doc, "s3:ListBucket") || !strings.Contains(doc, `"Action": ["s3:GetObject", "s3:PutObject"],`) || !strings.Contains(doc, `"Resource": "arn:aws:s3:::lvx-bucket/.lvx-deploy/scaling/srv-1/*"`) {
		t.Fatal("telemetry writes must be scoped to this service prefix without bucket listing")
	}
	if !strings.Contains(doc, `"cloudwatch:namespace": "LVXDeploy/Service"`) || !strings.Contains(doc, `"elasticloadbalancing:DescribeTargetHealth"`) {
		t.Fatal("policy missing scoped metric publication or target discovery")
	}
	wantSecret := "arn:aws:secretsmanager:*:*:secret:" + defaults.ProjectSecretsNamespace + "/prj-1/keys/*"
	if !strings.Contains(doc, wantSecret) {
		t.Fatalf("policy missing SM resource %q: %s", wantSecret, doc)
	}
	if !strings.Contains(doc, `"secretsmanager:GetSecretValue"`) {
		t.Fatal("policy missing GetSecretValue")
	}
	if strings.Contains(doc, "PutSecretValue") || strings.Contains(doc, "DeleteSecret") {
		t.Fatal("policy must not grant SM write/delete")
	}
}

func TestLaunchTemplateReady_RequiresCloudWatchConfig(t *testing.T) {
	obs := ObservedServiceState{
		LaunchTemplate:          state.AWSDeployResource{ID: "lt-1"},
		LTRootVolumeKnown:       true,
		LTRootVolumeGiB:         serviceRootVolumeGiB(),
		LTHasCloudWatchConfig:   false,
		LTHasServiceBootCommand: true,
		LTHasAuthEnvConfig:      true,
	}
	if launchTemplateReady(obs) {
		t.Fatal("expected not ready without CW userdata")
	}
	obs.LTHasCloudWatchConfig = true
	if !launchTemplateReady(obs) {
		t.Fatal("expected ready with CW userdata and volume")
	}
}

func TestLaunchTemplateReady_RequiresAuthEnv(t *testing.T) {
	obs := ObservedServiceState{
		LaunchTemplate:          state.AWSDeployResource{ID: "lt-1"},
		LTRootVolumeKnown:       true,
		LTRootVolumeGiB:         serviceRootVolumeGiB(),
		LTHasCloudWatchConfig:   true,
		LTHasServiceBootCommand: true,
		LTHasAuthEnvConfig:      false,
	}
	if launchTemplateReady(obs) {
		t.Fatal("expected not ready without auth env")
	}
	obs.LTHasAuthEnvConfig = true
	if !launchTemplateReady(obs) {
		t.Fatal("expected ready with auth env")
	}
}

func TestIamCreateReady_RequiresAuthPolicy(t *testing.T) {
	obs := ObservedServiceState{
		IAMRole: state.AWSDeployResource{ARN: "arn:aws:iam::123:role/lvx-srv-1"},
	}
	if iamCreateReady(obs) {
		t.Fatal("expected not ready without auth policy")
	}
	obs.AuthPolicyPresent = true
	if iamCreateReady(obs) {
		t.Fatal("expected not ready until the logs policy covers the usage log group")
	}
	obs.LogsPolicyUsageOK = true
	if !iamCreateReady(obs) {
		t.Fatal("expected ready with role + auth policy + usage logs policy")
	}
}
