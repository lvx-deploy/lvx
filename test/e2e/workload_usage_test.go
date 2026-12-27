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

func TestWorkloadUsageEventRejectsPrivateOrUnknownData(t *testing.T) {
	want := workloadUsageExpectation{ServiceID: "srv-test1234", EndpointID: "ept-test1234", KeyID: "key-test1234", Route: "/v1/chat/completions", Method: "POST", Stream: true}
	good := `{"event":"inference_request","request_id":"req-0123456789abcdef0123456789abcdef","request_bytes":0,"response_bytes":0,"timestamp":"2026-11-24T00:00:00Z","service_id":"srv-test1234","endpoint_id":"ept-test1234","key_id":"key-test1234","method":"POST","route":"/v1/chat/completions","status":200,"duration_ms":3,"stream":true,"input_tokens":12}`
	if err := validateWorkloadUsageEvent([]byte(good), want); err != nil {
		t.Fatal(err)
	}
	if err := validateWorkloadUsagePrivacy([]byte(good), want); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{
		strings.Replace(good, `"input_tokens":12`, `"prompt":"private-secret"`, 1),
		strings.Replace(good, `"input_tokens":12`, `"input_tokens":{"prompt":"private-secret"}`, 1),
		strings.Replace(good, `"stream":true`, `"stream":false`, 1),
		good + ` unexpected`,
	} {
		err := validateWorkloadUsageEvent([]byte(bad), want)
		if err == nil || strings.Contains(err.Error(), "private-secret") {
			t.Fatalf("unsafe usage event accepted or leaked: %v", err)
		}
		if strings.Contains(bad, "private-secret") && validateWorkloadUsagePrivacy([]byte(bad), want) == nil {
			t.Fatal("private field escaped the general usage privacy check")
		}
	}
}

func TestWaitForWorkloadUsageChecksAllExpectedRequests(t *testing.T) {
	base := workloadUsageExpectation{ServiceID: "srv-test1234", EndpointID: "ept-test1234", KeyID: "key-test1234", Route: "/v1/chat/completions", Method: "POST"}
	stream := base
	stream.Stream = true
	models := base
	models.Route = "/v1/models"
	models.Method = "GET"
	event := func(w workloadUsageExpectation) string {
		data, err := json.Marshal(map[string]any{"event": "inference_request", "request_id": "req-0123456789abcdef0123456789abcdef", "request_bytes": 0, "response_bytes": 0, "timestamp": "2026-11-24T00:00:00Z", "service_id": w.ServiceID, "endpoint_id": w.EndpointID, "key_id": w.KeyID, "route": w.Route, "method": w.Method, "status": 200, "duration_ms": 3, "stream": w.Stream})
		if err != nil {
			t.Fatal(err)
		}
		return string(data)
	}
	payload, err := json.Marshal(map[string]any{"events": []map[string]string{{"message": event(base)}, {"message": event(stream)}, {"message": event(models)}}})
	if err != nil {
		t.Fatal(err)
	}
	runner := livePreflightProcessFunc(func(context.Context, string, ...string) ([]byte, error) { return payload, nil })
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	scope := liveInventoryScope{ProjectID: "prj-test1234", Region: "us-west-2", Profile: "qualification-test"}
	if err := waitForWorkloadUsage(ctx, runner, scope, base.ServiceID, time.Now().Add(-time.Minute), []workloadUsageExpectation{base, stream, models}, []string{"fixture-secret"}, time.Nanosecond); err != nil {
		t.Fatal(err)
	}
}
