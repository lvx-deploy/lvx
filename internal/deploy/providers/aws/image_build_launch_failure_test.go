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
	"lvx-deploy/internal/deploy/providers/aws/workers/imagebuild"
	"strings"
	"testing"
	"time"

	"lvx-deploy/internal/ec2quota"
	"lvx-deploy/internal/types/common"
	"lvx-deploy/internal/types/state"

	smithy "github.com/aws/smithy-go"
)

func TestMarkImageBuildWorkerLaunchFailed_CapacityRetryable(t *testing.T) {
	task := &common.StagingTask{Status: common.StagingTaskStatusQueued}
	now := time.Now().UTC()
	err := &smithy.GenericAPIError{Code: "InsufficientInstanceCapacity", Message: "no g5 in az"}

	markImageBuildWorkerLaunchFailed(task, err, now)

	if task.Status != common.StagingTaskStatusFailed {
		t.Fatalf("status = %q", task.Status)
	}
	if task.Error == nil || !task.Error.Retryable {
		t.Fatalf("error = %+v, want retryable", task.Error)
	}

	si := state.Image{Component: state.Component{ID: "img-1"}}
	imagebuild.ApplyBuildTaskToImage(&si, task, "bucket", "us-west-2", now)
	if si.Status != state.ImageStatusError {
		t.Fatalf("image status = %q, want ERROR", si.Status)
	}
}

func TestBuildWorkerLaunchError_VcpuLimit(t *testing.T) {
	t.Parallel()
	raw := &smithy.GenericAPIError{Code: "VcpuLimitExceeded", Message: "visit http://aws.amazon.com/contact-us/ec2-request"}
	err := ec2quota.BuildWorkerLaunchError("img-test1234", "us-west-1", "g4dn.xlarge", raw)
	if err == nil {
		t.Fatal("expected error")
	}
	msg := err.Error()
	if !strings.Contains(msg, "img-test1234") {
		t.Fatalf("msg = %s", msg)
	}
	if strings.Contains(msg, "ec2-request") {
		t.Fatalf("unexpected SDK contact URL: %s", msg)
	}
	if !strings.Contains(msg, "L-DB2E81BA") {
		t.Fatalf("expected quota URL: %s", msg)
	}
}
