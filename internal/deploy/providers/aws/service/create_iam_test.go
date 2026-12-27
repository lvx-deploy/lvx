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
)

func TestServiceManagedPolicyARNs_SSMOnly(t *testing.T) {
	if len(serviceManagedPolicyARNs) != 1 {
		t.Fatalf("serviceManagedPolicyARNs = %#v, want SSM only", serviceManagedPolicyARNs)
	}
	if serviceManagedPolicyARNs[0] != ssmManagedPolicyARN {
		t.Fatalf("got %q, want %q", serviceManagedPolicyARNs[0], ssmManagedPolicyARN)
	}
	for _, arn := range serviceManagedPolicyARNs {
		if strings.Contains(arn, "AmazonEC2ContainerRegistry") {
			t.Fatalf("service role must not attach ECR policy, got %q", arn)
		}
	}
}
