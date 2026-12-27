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

package e2e

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func TestWorkloadOperationalLogReviewScopesInstanceAndDoesNotLeak(t *testing.T) {
	const instance = "i-0123456789abcdef0"
	events := []modelDiversityLogEvent{
		{LogStreamName: instance + "-cloud-init", Message: "LVX service boot: PyTorch CUDA preflight passed"},
		{LogStreamName: instance + "-cloud-init", Message: "LVX service boot: vLLM CUDA CLI preflight passed"},
		{LogStreamName: instance + "-cloud-init", Message: "LVX service boot: inference healthy with zero Docker restarts"},
		{LogStreamName: instance + "-docker", Message: "Initializing engine dtype=torch.float16 quantization=fp8"},
	}
	payload := func() []byte {
		out, err := json.Marshal(map[string]any{"events": events})
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	runner := livePreflightProcessFunc(func(context.Context, string, ...string) ([]byte, error) { return payload(), nil })
	scope := liveInventoryScope{ProjectID: "prj-test1234", Region: "us-west-2", Profile: "qualification-test"}
	review, err := reviewWorkloadOperationalLogs(context.Background(), runner, scope, "srv-test1234", instance, time.Now(), []string{"fixture-private-key"})
	if err != nil || len(review.DTypes) != 1 || review.DTypes[0] != "float16" || !review.FP8 {
		t.Fatalf("review=%+v err=%v", review, err)
	}
	events = append(events, modelDiversityLogEvent{LogStreamName: instance + "-docker", Message: "fixture-private-key"})
	_, err = reviewWorkloadOperationalLogs(context.Background(), runner, scope, "srv-test1234", instance, time.Now(), []string{"fixture-private-key"})
	if err == nil || strings.Contains(err.Error(), "fixture-private-key") {
		t.Fatalf("private value must be rejected without echo: %v", err)
	}
}
