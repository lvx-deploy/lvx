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
	"strings"
	"testing"
)

func TestWorkloadAPIChecksAuthChatAndStreamWithoutLeaking(t *testing.T) {
	token := "fixture-private-key"
	var seen int
	client := liveHTTPDoerFunc(func(r *http.Request) (*http.Response, error) {
		seen++
		if seen == 1 && r.Header.Get("Authorization") != "" {
			t.Error("missing-auth request sent a credential")
		}
		if seen == 2 && r.Header.Get("Authorization") != "Bearer qualification-invalid-token" {
			t.Error("invalid-auth request used the wrong credential")
		}
		if seen == 3 && r.Header.Get("Authorization") != "Bearer "+token {
			t.Error("model list missing authentication")
		}
		status, contentType, body := 200, "application/json", `{"data":[{"id":"fixture-model"}]}`
		if seen <= 2 {
			status, body = 401, `{}`
		}
		if seen > 3 && r.Header.Get("Authorization") != "Bearer "+token {
			t.Error("missing authentication")
		}
		if seen > 3 {
			body, err := io.ReadAll(r.Body)
			if err != nil || !strings.Contains(string(body), `"enable_thinking":false`) {
				t.Error("chat request did not disable thinking for baseline")
			}
		}
		if seen == 4 {
			body = `{"object":"chat.completion","choices":[{"message":{"role":"assistant","content":"fixture-private-output"}}]}`
		}
		if seen == 5 {
			contentType = "text/event-stream"
			body = "data: {\"object\":\"chat.completion.chunk\",\"choices\":[{\"delta\":{\"content\":\"fixture-private-output\"}}]}\n\ndata: [DONE]\n"
		}
		return &http.Response{StatusCode: status, Header: http.Header{"Content-Type": []string{contentType}}, Body: io.NopCloser(strings.NewReader(body))}, nil
	})
	observations, err := assertWorkloadAPI(context.Background(), client, "https://fixture.invalid", token, true)
	if err != nil || seen != 5 || len(observations) != 5 {
		t.Fatalf("observations=%+v requests=%d err=%v", observations, seen, err)
	}
	if out := fmt.Sprintf("%+v", observations); strings.Contains(out, token) || strings.Contains(out, "fixture-private-output") || strings.Contains(out, "fixture.invalid") {
		t.Fatalf("observation exposed private data: %s", out)
	}
}

func TestWorkloadReasoningAPITestsBothResponseForms(t *testing.T) {
	count := 0
	var firstSettings map[string]any
	client := liveHTTPDoerFunc(func(r *http.Request) (*http.Response, error) {
		count++
		body, typ := `{"data":[{"id":"fixture-model"}]}`, "application/json"
		if count > 1 {
			payload, err := io.ReadAll(r.Body)
			var settings map[string]any
			if err != nil || json.Unmarshal(payload, &settings) != nil {
				t.Fatal("invalid reasoning payload")
			}
			kwargs, _ := settings["chat_template_kwargs"].(map[string]any)
			if kwargs["enable_thinking"] != true || settings["max_tokens"] != float64(2048) || settings["seed"] != float64(42) || settings["temperature"] != float64(1) || settings["top_p"] != 0.95 || settings["presence_penalty"] != 1.5 {
				t.Error("reasoning smoke must use the bounded reviewed sampling settings")
			}
			if settings["stream"] != (count == 3) {
				t.Error("both response modes must be exercised")
			}
			delete(settings, "stream")
			if count == 2 {
				firstSettings = settings
			} else {
				a, _ := json.Marshal(firstSettings)
				b, _ := json.Marshal(settings)
				if string(a) != string(b) {
					t.Error("streaming and non-streaming requests must share sampling settings")
				}
			}
			body = `{"object":"chat.completion","choices":[{"message":{"role":"assistant","content":"private-content","reasoning":"private-reasoning"},"finish_reason":"stop"}]}`
		}
		if count == 3 {
			typ = "text/event-stream"
			body = strings.Join([]string{
				`data: {"object":"chat.completion.chunk","choices":[{"delta":{"role":"assistant"}}]}`,
				`data: {"object":"chat.completion.chunk","choices":[{"delta":{"reasoning":"private-reasoning"}}]}`,
				`data: {"object":"chat.completion.chunk","choices":[{"delta":{"content":"private-content"},"finish_reason":"stop"}]}`,
				"data: [DONE]",
			}, "\n\n") + "\n\n"
		}
		return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": []string{typ}}, Body: io.NopCloser(strings.NewReader(body))}, nil
	})
	obs, err := assertWorkloadReasoningAPI(context.Background(), client, "https://fixture.invalid", "fixture-token")
	if err != nil || count != 3 || len(obs) != 2 || strings.Contains(fmt.Sprint(obs), "private-") {
		t.Fatalf("observations=%+v calls=%d err=%v", obs, count, err)
	}
}
