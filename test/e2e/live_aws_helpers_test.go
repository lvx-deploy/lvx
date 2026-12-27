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
	"fmt"
	"io"
	"net/http"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"lvx-deploy/internal/defaults"
	"lvx-deploy/internal/repository"
	"lvx-deploy/internal/types/common"
	plantypes "lvx-deploy/internal/types/plan"
	"lvx-deploy/internal/types/state"
)

func TestLiveAWSOptInRequiresExactOne(t *testing.T) {
	for _, tc := range []struct {
		value string
		want  bool
	}{
		{value: "", want: false},
		{value: "true", want: false},
		{value: "yes", want: false},
		{value: "0", want: false},
		{value: "1", want: true},
		{value: " 1 ", want: true},
	} {
		t.Run(fmt.Sprintf("value_%q", tc.value), func(t *testing.T) {
			got := liveAWSOptedIn(func(name string) string {
				if name != EnvE2EAWS {
					t.Fatalf("unexpected environment lookup %q", name)
				}
				return tc.value
			})
			if got != tc.want {
				t.Fatalf("liveAWSOptedIn() = %t, want %t", got, tc.want)
			}
		})
	}
}

func TestLiveAWSScenarioOptInRequiresExactOne(t *testing.T) {
	const gate = "LVX_E2E_AWS_RUN_EXAMPLE"
	for value, want := range map[string]bool{"": false, "true": false, "1": true} {
		got := liveAWSScenarioOptedIn(func(name string) string {
			if name != gate {
				t.Fatalf("unexpected environment lookup %q", name)
			}
			return value
		}, gate)
		if got != want {
			t.Fatalf("value %q: got %t, want %t", value, got, want)
		}
	}
}

func TestLoadLiveAWSProjectRequiresAcknowledgedCompleteBootstrap(t *testing.T) {
	dir := t.TempDir()
	writeLiveAWSProjectFixture(t, dir, true)

	project, err := loadLiveAWSProject(dir, "prj-test1234")
	if err != nil {
		t.Fatal(err)
	}
	if project.ProjectID != "prj-test1234" || project.Name != "live-e2e-fixture" || project.Region != "us-west-2" {
		t.Fatalf("unexpected project metadata: %+v", project)
	}
	if project.AccountID != "123456789012" {
		t.Fatalf("account ID = %q", project.AccountID)
	}

	if _, err := loadLiveAWSProject(dir, "prj-other123"); err == nil || !strings.Contains(err.Error(), "does not match acknowledged") {
		t.Fatalf("expected acknowledged project mismatch, got %v", err)
	}
}

func TestLoadLiveAWSProjectRejectsIncompleteBootstrap(t *testing.T) {
	dir := t.TempDir()
	writeLiveAWSProjectFixture(t, dir, false)

	if _, err := loadLiveAWSProject(dir, "prj-test1234"); err == nil || !strings.Contains(err.Error(), "not completely bootstrapped") {
		t.Fatalf("expected incomplete bootstrap error, got %v", err)
	}
}

func writeLiveAWSProjectFixture(t *testing.T, dir string, complete bool) {
	t.Helper()
	repo := repository.NewWithPaths(
		filepath.Join(dir, defaults.PlanFileName),
		filepath.Join(dir, defaults.StateFileName),
	)
	if err := repo.WritePlan(plantypes.Project{
		Name: "live-e2e-fixture",
		ID:   "prj-test1234",
		Provider: plantypes.Provider{AWS: &plantypes.ProviderAWS{
			Region:  "us-west-2",
			Profile: "qualification-test",
		}},
		Network: plantypes.DefaultNetwork(plantypes.DefaultNetworkCIDR, plantypes.DefaultNetworkZoneCount),
	}); err != nil {
		t.Fatal(err)
	}
	awsState := &state.ProviderAWS{
		Region:                    "us-west-2",
		AccountID:                 "123456789012",
		BootstrapStackName:        "lvx-prj-test1234-bootstrap",
		BootstrapTemplateVersion:  "23",
		AutomationRoleARN:         "arn:aws:iam::123456789012:role/LvxDeployAutomationRole-prj-test1234",
		SessionRoleARN:            "arn:aws:iam::123456789012:role/LvxDeploySessionRole-prj-test1234",
		SessionInstanceProfileARN: "arn:aws:iam::123456789012:instance-profile/LvxDeploySessionRole-prj-test1234",
	}
	if !complete {
		awsState.SessionRoleARN = ""
	}
	if err := repo.WriteState(state.Project{
		Name:     "live-e2e-fixture",
		ID:       "prj-test1234",
		Provider: state.ProjectProvider{AWS: awsState},
	}); err != nil {
		t.Fatal(err)
	}
}

func TestCommandEnvSeparatesOfflineAndLiveAWS(t *testing.T) {
	base := []string{
		"PATH=/bin",
		defaults.E2EStubAWSEnv + "=1",
		defaults.E2EStubEC2OfferingsEnv + "=1",
	}

	offline := envMap(commandEnv(base, false, nil))
	if offline[defaults.E2EStubEC2OfferingsEnv] != "1" {
		t.Fatalf("offline EC2 offerings stub = %q", offline[defaults.E2EStubEC2OfferingsEnv])
	}

	live := envMap(commandEnv(base, true, nil))
	if live[defaults.E2EStubAWSEnv] != "" || live[defaults.E2EStubEC2OfferingsEnv] != "" {
		t.Fatalf("live stubs were not cleared: %+v", live)
	}
}

func envMap(entries []string) map[string]string {
	result := make(map[string]string, len(entries))
	for _, entry := range entries {
		key, value, ok := strings.Cut(entry, "=")
		if ok {
			result[key] = value
		}
	}
	return result
}

func TestLiveComponentRecorderStoresOnlyValidatedIDs(t *testing.T) {
	recorder := newLiveComponentRecorder()
	if err := recorder.Record(common.ComponentKindService, "srv-test1234"); err != nil {
		t.Fatal(err)
	}
	if err := recorder.Record(common.ComponentKindImage, "img-test1234"); err != nil {
		t.Fatal(err)
	}
	if err := recorder.Record(common.ComponentKindService, "srv-test1234"); err != nil {
		t.Fatal(err)
	}
	if err := recorder.Record(common.ComponentKindKey, "secret-token-value"); err == nil {
		t.Fatal("expected non-component secret-like value to be rejected")
	}

	got := recorder.Snapshot()
	want := []liveComponentEvidence{
		{Kind: common.ComponentKindImage, ID: "img-test1234"},
		{Kind: common.ComponentKindService, ID: "srv-test1234"},
	}
	if !slices.Equal(got, want) {
		t.Fatalf("snapshot = %+v, want %+v", got, want)
	}
}

type sequenceLiveStateReader struct {
	projects []state.Project
	next     int
}

func (r *sequenceLiveStateReader) ReadState() (state.Project, error) {
	if len(r.projects) == 0 {
		return state.Project{}, fmt.Errorf("no fake states")
	}
	index := r.next
	if index >= len(r.projects) {
		index = len(r.projects) - 1
	}
	if r.next < len(r.projects) {
		r.next++
	}
	return r.projects[index], nil
}

func TestWaitForLiveImageTerminalUsesBoundedSanitizedState(t *testing.T) {
	running := state.Project{Images: []state.Image{{
		Component: state.ComponentID("img-test1234"),
		Status:    state.ImageStatusBuilding,
		Build: state.ImageBuild{
			Status: common.StagingTaskStatusRunning,
			Phase:  common.StagingPhaseWarming,
			TaskID: "tsk-test1234",
			Worker: &common.StagingWorkerSnapshot{
				InstanceID:    "i-0123456789",
				LogGroupName:  "/lvx/builds",
				LogStreamName: "image/img-test1234/attempt-1",
			},
		},
	}}}
	ready := running
	ready.Images = append([]state.Image(nil), running.Images...)
	ready.Images[0].Status = state.ImageStatusReady
	ready.Images[0].Build.Status = common.StagingTaskStatusSucceeded
	ready.Images[0].Build.Destination.AMIID = "ami-0123456789"
	ready.Images[0].Build.Destination.RootSnapshotIDs = []string{"snap-0123456789"}

	reader := &sequenceLiveStateReader{projects: []state.Project{running, ready}}
	observation, err := waitForLiveImageTerminal(context.Background(), reader, "img-test1234", livePollOptions{
		Interval: time.Millisecond,
		Timeout:  time.Second,
	})
	if err != nil {
		t.Fatal(err)
	}
	if !observation.Succeeded() || observation.WorkerInstance != "i-0123456789" ||
		observation.LogStream != "image/img-test1234/attempt-1" || observation.AMI != "ami-0123456789" ||
		len(observation.SnapshotIDs) != 1 || observation.SnapshotIDs[0] != "snap-0123456789" {
		t.Fatalf("unexpected terminal observation: %+v", observation)
	}
	if strings.Contains(observation.Diagnostic(), "secret") || len(observation.Diagnostic()) > 515 {
		t.Fatalf("unsafe or unbounded diagnostic: %q", observation.Diagnostic())
	}
}

func TestWaitForLiveServiceTerminalTimeoutOmitsJournalError(t *testing.T) {
	reader := &sequenceLiveStateReader{projects: []state.Project{{Services: []state.Service{{
		Component: state.ComponentID("srv-test1234"),
		Status:    state.ServiceStatusDeploying,
		AWS: &state.ServiceAWS{DeployJournal: &state.AWSDeployJournal{
			Status:      state.StatusRunning,
			CurrentStep: "aws.service.wait_ready",
			Error:       "Authorization: Bearer must-not-leak",
		}},
	}}}}}
	observation, err := waitForLiveServiceTerminal(context.Background(), reader, "srv-test1234", livePollOptions{
		Interval: time.Millisecond,
		Timeout:  5 * time.Millisecond,
	})
	if err == nil {
		t.Fatal("expected bounded timeout")
	}
	combined := err.Error() + observation.Diagnostic()
	if strings.Contains(combined, "must-not-leak") || strings.Contains(combined, "Bearer") {
		t.Fatalf("diagnostic leaked journal error: %s", combined)
	}
	if !strings.Contains(combined, "aws.service.wait_ready") {
		t.Fatalf("diagnostic omitted bounded current step: %s", combined)
	}
}

func TestWaitForLiveServiceTerminalReturnsActive(t *testing.T) {
	reader := &sequenceLiveStateReader{projects: []state.Project{
		{Services: []state.Service{{
			Component: state.ComponentID("srv-test1234"),
			Status:    state.ServiceStatusDeploying,
		}}},
		{Services: []state.Service{{
			Component: state.ComponentID("srv-test1234"),
			Status:    state.ServiceStatusActive,
		}}},
	}}
	observation, err := waitForLiveServiceTerminal(context.Background(), reader, "srv-test1234", livePollOptions{
		Interval: time.Millisecond,
		Timeout:  time.Second,
	})
	if err != nil {
		t.Fatal(err)
	}
	if !observation.Succeeded() {
		t.Fatalf("unexpected service observation: %+v", observation)
	}
}

type liveHTTPDoerFunc func(*http.Request) (*http.Response, error)

func (f liveHTTPDoerFunc) Do(request *http.Request) (*http.Response, error) {
	return f(request)
}

func TestLiveHTTPAssertionsReturnStatusAndShapeOnly(t *testing.T) {
	request, err := http.NewRequest(http.MethodGet, "https://api.example.test/v1/models?token=must-not-leak", nil)
	if err != nil {
		t.Fatal(err)
	}
	request.Header.Set("Authorization", "Bearer must-not-leak")
	client := liveHTTPDoerFunc(func(got *http.Request) (*http.Response, error) {
		if got.Header.Get("Authorization") == "" {
			t.Fatal("test request lost authorization header")
		}
		return &http.Response{
			StatusCode: http.StatusOK,
			Header:     http.Header{"Content-Type": []string{"application/json; charset=utf-8"}},
			Body:       io.NopCloser(strings.NewReader(`{"data":[{"id":"private-model-output"}]}`)),
		}, nil
	})

	observation, err := assertLiveJSONResponse(context.Background(), client, request, http.StatusOK, liveJSONShape{
		RequiredNonEmptyArrays: []string{"data"},
	})
	if err != nil {
		t.Fatal(err)
	}
	serialized := fmt.Sprintf("%+v", observation)
	if observation.Route != "/v1/models" || observation.StatusCode != http.StatusOK || observation.Shape != "data non-empty array" {
		t.Fatalf("unexpected observation: %+v", observation)
	}
	if strings.Contains(serialized, "must-not-leak") || strings.Contains(serialized, "private-model-output") || strings.Contains(serialized, "api.example.test") {
		t.Fatalf("sanitized observation leaked request or response data: %s", serialized)
	}
}

func TestLiveHTTPStatusDoesNotRetainErrorBody(t *testing.T) {
	request, err := http.NewRequest(http.MethodGet, "https://api.example.test/v1/models?key=must-not-leak", nil)
	if err != nil {
		t.Fatal(err)
	}
	client := liveHTTPDoerFunc(func(*http.Request) (*http.Response, error) {
		return &http.Response{
			StatusCode: http.StatusUnauthorized,
			Header:     http.Header{"Content-Type": []string{"application/json"}},
			Body:       io.NopCloser(strings.NewReader(`{"error":"Bearer must-not-leak"}`)),
		}, nil
	})
	observation, err := assertLiveHTTPStatus(context.Background(), client, request, http.StatusUnauthorized)
	if err != nil {
		t.Fatal(err)
	}
	if serialized := fmt.Sprintf("%+v", observation); strings.Contains(serialized, "must-not-leak") || strings.Contains(serialized, "api.example.test") {
		t.Fatalf("status observation leaked request or response data: %s", serialized)
	}
}

func TestLiveSSEAssertionDoesNotRetainChunks(t *testing.T) {
	request, err := http.NewRequest(http.MethodPost, "https://api.example.test/v1/chat/completions", nil)
	if err != nil {
		t.Fatal(err)
	}
	client := liveHTTPDoerFunc(func(*http.Request) (*http.Response, error) {
		return &http.Response{
			StatusCode: http.StatusOK,
			Header:     http.Header{"Content-Type": []string{"text/event-stream"}},
			Body:       io.NopCloser(strings.NewReader("data: generated-private-content\n\ndata: [DONE]\n")),
		}, nil
	})
	observation, err := assertLiveSSEDone(context.Background(), client, request, http.StatusOK)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(fmt.Sprintf("%+v", observation), "generated-private-content") {
		t.Fatalf("SSE observation retained generated content: %+v", observation)
	}
}

func TestLiveChatSSEValidatesShapeWithoutRetainingContent(t *testing.T) {
	request, err := http.NewRequest(http.MethodPost, "https://api.example.test/v1/chat/completions", nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name, body string
		fail       bool
	}{
		{"valid", "data: {\"object\":\"chat.completion.chunk\",\"choices\":[{\"delta\":{\"content\":\"private-response\"}}]}\n\ndata: [DONE]\n", false},
		{"missing content", "data: {\"object\":\"chat.completion.chunk\",\"choices\":[]}\n\ndata: [DONE]\n", true},
		{"usage-only chunk", "data: {\"object\":\"chat.completion.chunk\",\"choices\":[],\"usage\":{\"total_tokens\":4}}\n\ndata: [DONE]\n", true},
		{"invalid event", "data: private-response\n\ndata: [DONE]\n", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			client := liveHTTPDoerFunc(func(*http.Request) (*http.Response, error) {
				return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": []string{"text/event-stream"}}, Body: io.NopCloser(strings.NewReader(tc.body))}, nil
			})
			observation, err := assertLiveChatSSE(context.Background(), client, request)
			if (err != nil) != tc.fail || strings.Contains(fmt.Sprintf("%+v %v", observation, err), "private-response") {
				t.Fatalf("observation=%+v err=%v", observation, err)
			}
		})
	}
}

func TestLiveChatCompletionRequiresAssistantContent(t *testing.T) {
	request, err := http.NewRequest(http.MethodPost, "https://api.example.test/v1/chat/completions", nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		body string
		fail bool
	}{
		{`{"object":"chat.completion","choices":[{"message":{"role":"assistant","content":"private-response"}}]}`, false},
		{`{"object":"chat.completion","choices":[{"message":{"role":"assistant","content":""}}]}`, true},
		{`{"object":"chat.completion","choices":[{"message":{"role":"user","content":"private-response"}}]}`, true},
	} {
		client := liveHTTPDoerFunc(func(*http.Request) (*http.Response, error) {
			return &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(tc.body))}, nil
		})
		observation, err := assertLiveChatCompletion(context.Background(), client, request)
		if (err != nil) != tc.fail || strings.Contains(fmt.Sprintf("%+v %v", observation, err), "private-response") {
			t.Fatalf("observation=%+v err=%v", observation, err)
		}
	}
}

func TestLiveReasoningAssertionsRequireSeparatedOutput(t *testing.T) {
	request, err := http.NewRequest(http.MethodPost, "https://api.example.test/v1/chat/completions", nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ stream, includeReasoning, fail bool }{{false, true, false}, {false, false, true}, {true, true, false}, {true, false, true}} {
		reasoning := ""
		if tc.includeReasoning {
			reasoning = `,"reasoning":"fixture-private-reasoning"`
		}
		body := `{"object":"chat.completion","choices":[{"message":{"role":"assistant","content":"fixture-private-content"` + reasoning + `},"finish_reason":"stop"}]}`
		contentType := "application/json"
		if tc.stream {
			contentType = "text/event-stream"
			body = "data: " + `{"object":"chat.completion.chunk","choices":[{"delta":{"content":"fixture-private-content"` + reasoning + `},"finish_reason":"stop"}]}` + "\n\ndata: [DONE]\n"
		}
		client := liveHTTPDoerFunc(func(*http.Request) (*http.Response, error) {
			return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": []string{contentType}}, Body: io.NopCloser(strings.NewReader(body))}, nil
		})
		var observation liveHTTPObservation
		if tc.stream {
			observation, err = assertLiveChatSSEMode(context.Background(), client, request, true)
		} else {
			observation, err = assertLiveReasoningCompletion(context.Background(), client, request)
		}
		if (err != nil) != tc.fail || strings.Contains(fmt.Sprintf("%+v %v", observation, err), "fixture-private") {
			t.Fatalf("observation=%+v err=%v", observation, err)
		}
	}
}

func TestLiveReasoningDiagnosticsDistinguishTruncationAndProtocolFailure(t *testing.T) {
	for _, stream := range []bool{false, true} {
		for _, tc := range []struct {
			name, finishReason       string
			content, reasoning, done bool
			wantError                string
		}{
			{"complete", "stop", true, true, true, ""},
			{"reasoning exhausts budget", "length", false, true, true, "content=false reasoning=true"},
			{"answer truncated", "length", true, true, true, "finish_reason=length"},
			{"missing reasoning", "stop", true, false, true, "reasoning=false"},
			{"missing finish reason", "", true, true, true, "finish_reason=missing"},
			{"untrusted finish reason", "fixture-private-finish-value", true, true, true, "finish_reason=unknown"},
			{"missing done", "stop", true, true, false, "done=false"},
		} {
			t.Run(fmt.Sprintf("stream=%t/%s", stream, tc.name), func(t *testing.T) {
				if !stream && tc.name == "missing done" {
					return // JSON completions have no SSE terminal marker.
				}
				message := map[string]string{"role": "assistant"}
				if tc.content {
					message["content"] = "fixture-private-answer"
				}
				if tc.reasoning {
					message["reasoning"] = "fixture-private-reasoning"
				}
				choice := map[string]any{"message": message, "finish_reason": tc.finishReason}
				document := map[string]any{"object": "chat.completion", "choices": []any{choice}}
				body, err := json.Marshal(document)
				if err != nil {
					t.Fatal(err)
				}
				contentType := "application/json"
				if stream {
					// A reasoning delta, optional answer delta, and separate terminal
					// choice match real streamed responses, including length stops.
					contentType = "text/event-stream"
					body = nil
					for _, field := range []string{"reasoning", "content"} {
						if value := message[field]; value != "" {
							event, _ := json.Marshal(map[string]any{"object": "chat.completion.chunk", "choices": []any{map[string]any{"delta": map[string]string{field: value}}}})
							body = append(body, []byte("data: "+string(event)+"\n\n")...)
						}
					}
					event, _ := json.Marshal(map[string]any{"object": "chat.completion.chunk", "choices": []any{map[string]any{"delta": map[string]string{}, "finish_reason": tc.finishReason}}})
					body = append(body, []byte("data: "+string(event)+"\n\n")...)
					if tc.done {
						body = append(body, []byte("data: [DONE]\n\n")...)
					}
				}
				client := liveHTTPDoerFunc(func(*http.Request) (*http.Response, error) {
					return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": []string{contentType}}, Body: io.NopCloser(strings.NewReader(string(body)))}, nil
				})
				request, err := http.NewRequest(http.MethodPost, "https://fixture-private-host/v1/chat/completions", nil)
				if err != nil {
					t.Fatal(err)
				}
				var observation liveHTTPObservation
				if stream {
					observation, err = assertLiveChatSSEMode(context.Background(), client, request, true)
				} else {
					observation, err = assertLiveReasoningCompletion(context.Background(), client, request)
				}
				if tc.wantError == "" && err != nil || tc.wantError != "" && (err == nil || !strings.Contains(err.Error(), tc.wantError)) {
					t.Fatalf("error=%v, want %q", err, tc.wantError)
				}
				if strings.Contains(fmt.Sprintf("%+v %v", observation, err), "fixture-private") {
					t.Fatal("reasoning diagnostic exposed response or request content")
				}
			})
		}
	}
}

func TestLiveKeyRateLimitDistinguishesOther429Responses(t *testing.T) {
	request, err := http.NewRequest(http.MethodGet, "https://api.example.test/v1/models", nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		typ  string
		fail bool
	}{{"rate_limit_error", false}, {"pre_auth_rate_limit_error", true}} {
		count := 0
		client := liveHTTPDoerFunc(func(*http.Request) (*http.Response, error) {
			count++
			if count == 1 {
				return &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(strings.NewReader("{}"))}, nil
			}
			return &http.Response{StatusCode: 429, Header: http.Header{"Retry-After": []string{"1"}}, Body: io.NopCloser(strings.NewReader(`{"error":{"type":"` + tc.typ + `"}}`))}, nil
		})
		_, err := assertLiveKeyRateLimit(context.Background(), client, request, 3)
		if (err != nil) != tc.fail || count != 2 {
			t.Fatalf("type=%s count=%d err=%v", tc.typ, count, err)
		}
	}
}

type fakeLiveProcessRunner struct {
	name   string
	args   []string
	output []byte
	err    error
}

func (f *fakeLiveProcessRunner) Run(_ context.Context, name string, args ...string) ([]byte, error) {
	f.name = name
	f.args = append([]string(nil), args...)
	return f.output, f.err
}

func TestQueryLiveProjectTagInventoryIsExactlyScoped(t *testing.T) {
	runner := &fakeLiveProcessRunner{output: []byte(`{
  "ResourceTagMappingList": [{
    "ResourceARN": "arn:aws:ec2:us-west-2:123456789012:instance/i-0123456789",
    "Tags": [
      {"Key":"lvx-deploy:managed","Value":"true"},
      {"Key":"lvx-deploy:project_id","Value":"prj-test1234"},
      {"Key":"lvx-deploy:component","Value":"service"},
      {"Key":"lvx-deploy:resource","Value":"instance"}
    ]
  }]
}`)}
	resources, err := queryLiveProjectTagInventory(context.Background(), runner, liveInventoryScope{
		ProjectID: "prj-test1234",
		Region:    "us-west-2",
		Profile:   "qualification-test",
	})
	if err != nil {
		t.Fatal(err)
	}
	if runner.name != "aws" {
		t.Fatalf("process = %q", runner.name)
	}
	joinedArgs := strings.Join(runner.args, " ")
	for _, required := range []string{
		"Key=lvx-deploy:managed,Values=true",
		"Key=lvx-deploy:project_id,Values=prj-test1234",
		"--region us-west-2",
		"--profile qualification-test",
	} {
		if !strings.Contains(joinedArgs, required) {
			t.Fatalf("inventory arguments missing %q: %s", required, joinedArgs)
		}
	}
	if len(resources) != 1 || resources[0].Component != "service" || resources[0].Resource != "instance" {
		t.Fatalf("unexpected resources: %+v", resources)
	}
	if got := resources[0].SanitizedARN(); strings.Contains(got, "123456789012") || !strings.Contains(got, "<account>") {
		t.Fatalf("account was not redacted from evidence ARN: %s", got)
	}
}

func TestQueryLiveProjectTagInventoryRejectsUnresolvedScope(t *testing.T) {
	runner := &fakeLiveProcessRunner{}
	for _, projectID := range []string{"", "*", "prj-${PROJECT}", "prj-too-short"} {
		if _, err := queryLiveProjectTagInventory(context.Background(), runner, liveInventoryScope{ProjectID: projectID, Region: "us-west-2"}); err == nil {
			t.Fatalf("expected project scope %q to be rejected", projectID)
		}
	}
	if runner.name != "" {
		t.Fatalf("invalid scope invoked process %q", runner.name)
	}
}

func TestQueryLiveProjectTagInventoryRejectsOutOfScopeResponse(t *testing.T) {
	runner := &fakeLiveProcessRunner{output: []byte(`{
  "ResourceTagMappingList": [{
    "ResourceARN": "arn:aws:s3:::foreign-bucket",
    "Tags": [
      {"Key":"lvx-deploy:managed","Value":"true"},
      {"Key":"lvx-deploy:project_id","Value":"prj-other123"}
    ]
  }]
}`)}
	_, err := queryLiveProjectTagInventory(context.Background(), runner, liveInventoryScope{
		ProjectID: "prj-test1234",
		Region:    "us-west-2",
	})
	if err == nil || !strings.Contains(err.Error(), "outside project") {
		t.Fatalf("expected out-of-scope response rejection, got %v", err)
	}
}

func TestLiveFailureCleanupRequiresExactIDsAndRunsOnlyAfterFailure(t *testing.T) {
	called := 0
	cleanup := liveFailureCleanup{
		Target: liveCleanupTarget{
			ProjectID:   "prj-test1234",
			Kind:        common.ComponentKindService,
			ComponentID: "srv-test1234",
		},
		Timeout: time.Second,
		Action: func(_ context.Context, target liveCleanupTarget) error {
			called++
			if target.ProjectID != "prj-test1234" || target.ComponentID != "srv-test1234" {
				t.Fatalf("cleanup received unresolved target: %+v", target)
			}
			return nil
		},
	}
	if err := cleanup.run(false); err != nil {
		t.Fatal(err)
	}
	if called != 0 {
		t.Fatal("cleanup ran for passing test")
	}
	if err := cleanup.run(true); err != nil {
		t.Fatal(err)
	}
	if called != 1 {
		t.Fatalf("cleanup calls = %d, want 1", called)
	}

	cleanup.Target.ComponentID = "srv-*"
	if err := cleanup.run(true); err == nil {
		t.Fatal("expected wildcard cleanup target to be rejected")
	}
}

func TestRegisterLiveFailureCleanupCanBeDisarmedAfterSuccessfulTeardown(t *testing.T) {
	called := 0
	registration := &liveFailureCleanupRegistration{armed: true, cleanup: liveFailureCleanup{
		Target: liveCleanupTarget{
			ProjectID:   "prj-test1234",
			Kind:        common.ComponentKindProject,
			ComponentID: "prj-test1234",
		},
		Timeout: time.Second,
		Action: func(context.Context, liveCleanupTarget) error {
			called++
			return nil
		},
	}}
	registration.disarm()
	if err := registration.run(true); err != nil {
		t.Fatal(err)
	}
	if called != 0 {
		t.Fatalf("disarmed cleanup calls = %d, want 0", called)
	}
}
