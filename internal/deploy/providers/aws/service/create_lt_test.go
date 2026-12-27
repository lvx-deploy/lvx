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
	"testing"

	"lvx-deploy/internal/defaults"
	"lvx-deploy/internal/types"

	"github.com/aws/aws-sdk-go-v2/aws"
	ec2types "github.com/aws/aws-sdk-go-v2/service/ec2/types"
)

func TestLaunchTemplateData_RootVolumeSize(t *testing.T) {
	d := &Deployer{
		provider: fakeProvider{},
		service:  types.Service{ID: "srv-1"},
		state:    &ServiceDeploymentState{SecurityGroupID: "sg-1"},
	}
	data := d.launchTemplateData("ami-1", "g5.xlarge", "#!/bin/bash", map[string]string{}, "lvx-srv-1", 500)
	if len(data.BlockDeviceMappings) != 1 || data.BlockDeviceMappings[0].Ebs == nil {
		t.Fatal("expected root EBS mapping")
	}
	if got := aws.ToInt32(data.BlockDeviceMappings[0].Ebs.VolumeSize); got != 500 {
		t.Fatalf("VolumeSize=%d want 500", got)
	}
}

func TestLaunchTemplateUserDataHasCloudWatch(t *testing.T) {
	group := defaults.CloudWatchServiceLogGroup("prj-test", "srv-1")
	raw := []byte("export LVX_LOG_GROUP=\"" + group + "\"\n")
	if !launchTemplateUserDataHasCloudWatch(raw, group) {
		t.Fatal("expected CW marker detection")
	}
	if launchTemplateUserDataHasCloudWatch(raw, "/lvx/other") {
		t.Fatal("expected mismatch to fail")
	}
}

func TestLaunchTemplateUserDataHasServiceBoot(t *testing.T) {
	raw := []byte(serviceContainerLauncher + "\n# " + serviceBootMarker + "\n")
	if !launchTemplateUserDataHasServiceBoot(raw) {
		t.Fatal("expected inference launcher and current marker")
	}
	if launchTemplateUserDataHasServiceBoot([]byte(serviceContainerLauncher)) {
		t.Fatal("launcher without marker must not be ready")
	}
	if launchTemplateUserDataHasServiceBoot([]byte("unrelated command\n# " + serviceBootMarker)) {
		t.Fatal("marker without launcher must not be ready")
	}

}

func TestLaunchTemplateUserDataHasAuthEnv(t *testing.T) {
	raw := []byte("export LVX_SERVICE_ID=\"srv-1\"\nexport LVX_BUCKET=\"lvx-bucket\"\nsystemctl enable --now lvx-auth\n# " + serviceBootMarker + "\n")
	if !launchTemplateUserDataHasAuthEnv(raw) {
		t.Fatal("expected auth sidecar detection")
	}
	if launchTemplateUserDataHasAuthEnv([]byte("export LVX_SERVICE_ID=\"srv-1\"\nexport LVX_BUCKET=\"lvx-bucket\"\n")) {
		t.Fatal("Phase 3 env alone must not count as sidecar-ready")
	}
}

func TestRootVolumeGiBFromLaunchTemplateData(t *testing.T) {
	size := int32(500)
	got := rootVolumeGiBFromLaunchTemplateData(&ec2types.ResponseLaunchTemplateData{
		BlockDeviceMappings: []ec2types.LaunchTemplateBlockDeviceMapping{
			{Ebs: &ec2types.LaunchTemplateEbsBlockDevice{VolumeSize: &size}},
		},
	})
	if got != 500 {
		t.Fatalf("got %d", got)
	}
	if rootVolumeGiBFromLaunchTemplateData(nil) != 0 {
		t.Fatal("expected 0 for nil data")
	}
}
