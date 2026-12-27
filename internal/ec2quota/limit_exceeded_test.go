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

package ec2quota

import (
	"errors"
	"strings"
	"testing"

	smithy "github.com/aws/smithy-go"
)

func TestIsVcpuLimitExceeded(t *testing.T) {
	t.Parallel()
	vcpu := &smithy.GenericAPIError{Code: "VcpuLimitExceeded", Message: "limit 8"}
	if !IsVcpuLimitExceeded(vcpu) {
		t.Fatal("expected VcpuLimitExceeded API error")
	}
	capacity := &smithy.GenericAPIError{Code: "InsufficientInstanceCapacity", Message: "no capacity"}
	if IsVcpuLimitExceeded(capacity) {
		t.Fatal("expected false for InsufficientInstanceCapacity")
	}
	embedded := errors.New("status_message=api error VcpuLimitExceeded: bucket full")
	if !IsVcpuLimitExceeded(embedded) {
		t.Fatal("expected string fallback")
	}
}

func TestLimitExceededMessageMappedFamily(t *testing.T) {
	t.Parallel()
	msg := LimitExceededMessage("us-west-1", "g4dn.xlarge")
	if !strings.Contains(msg, "G and VT") {
		t.Fatalf("message:\n%s", msg)
	}
	if !strings.Contains(msg, "L-DB2E81BA") {
		t.Fatalf("expected quota URL:\n%s", msg)
	}
	if strings.Contains(msg, "ec2-request") {
		t.Fatalf("unexpected AWS contact URL:\n%s", msg)
	}
}

func TestLimitExceededMessageUnmappedFamily(t *testing.T) {
	t.Parallel()
	msg := LimitExceededMessage("eu-west-1", "inf2.xlarge")
	if !strings.Contains(msg, "servicequotas/home/services/ec2/quotas") {
		t.Fatalf("expected EC2 quotas home:\n%s", msg)
	}
	if strings.Contains(msg, "L-DB2E81BA") {
		t.Fatalf("unexpected family-specific code:\n%s", msg)
	}
}

func TestServiceLaunchFailureError(t *testing.T) {
	t.Parallel()
	err := ServiceLaunchFailureError("srv-test1234", "us-west-1", "g5.xlarge")
	if err == nil || !strings.Contains(err.Error(), "srv-test1234") {
		t.Fatalf("err = %v", err)
	}
	if !strings.Contains(err.Error(), "L-DB2E81BA") {
		t.Fatalf("err = %v", err)
	}
}
