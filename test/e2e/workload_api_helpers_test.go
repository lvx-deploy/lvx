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
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
)

// assertWorkloadAPI checks authentication, model discovery, chat and streaming.
// The returned observations contain no token, prompt, output, or endpoint URL.
const workloadSyntheticPrompt = "Reply exactly with this marker: LVX-QUAL-83F2C1."

func assertWorkloadAPI(ctx context.Context, client liveHTTPDoer, origin, token string, disableThinking bool) ([]liveHTTPObservation, error) {
	return assertWorkloadAPICapture(ctx, client, origin, token, disableThinking, nil)
}

// privateOutputs is retained only in memory for the later operational-log
// privacy check; it must never be printed or written into public evidence.
func assertWorkloadAPICapture(ctx context.Context, client liveHTTPDoer, origin, token string, disableThinking bool, privateOutputs *[]string) ([]liveHTTPObservation, error) {
	if token == "" {
		return nil, fmt.Errorf("workload API key is required")
	}
	base := strings.TrimRight(origin, "/")
	var observations []liveHTTPObservation
	var failures error
	for _, credential := range []string{"", "qualification-invalid-token"} {
		req, err := http.NewRequest(http.MethodGet, base+"/v1/models", nil)
		if err != nil {
			return observations, fmt.Errorf("construct model request")
		}
		if credential != "" {
			req.Header.Set("Authorization", "Bearer "+credential)
		}
		obs, err := assertLiveHTTPStatus(ctx, client, req, http.StatusUnauthorized)
		if err != nil {
			return observations, err
		}
		observations = append(observations, obs)
	}
	modelID, models, err := waitForLiveModelList(ctx, client, base, token)
	if err != nil {
		return observations, errors.Join(failures, err)
	}
	observations = append(observations, models)
	for _, stream := range []bool{false, true} {
		payload := map[string]any{"model": modelID, "messages": []map[string]string{{"role": "user", "content": workloadSyntheticPrompt}}, "max_tokens": 32, "stream": stream}
		if disableThinking {
			payload["chat_template_kwargs"] = map[string]bool{"enable_thinking": false}
		}
		body, err := json.Marshal(payload)
		if err != nil {
			return observations, fmt.Errorf("construct chat payload")
		}
		req, err := http.NewRequest(http.MethodPost, base+"/v1/chat/completions", bytes.NewReader(body))
		if err != nil {
			return observations, fmt.Errorf("construct chat request")
		}
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Content-Type", "application/json")
		var obs liveHTTPObservation
		var privateOutput string
		if stream {
			obs, err = assertLiveChatSSECapture(ctx, client, req, false, &privateOutput)
		} else {
			obs, err = assertLiveChatCompletionCapture(ctx, client, req, &privateOutput)
		}
		if err != nil {
			failures = errors.Join(failures, err)
		}
		observations = append(observations, obs)
		if err == nil && privateOutputs != nil {
			*privateOutputs = append(*privateOutputs, privateOutput)
		}
	}
	return observations, failures
}

// assertWorkloadReasoningAPI is a separate bounded smoke for architectures
// with a derived reasoning parser; baseline traffic keeps thinking disabled.
func assertWorkloadReasoningAPI(ctx context.Context, client liveHTTPDoer, origin, token string) ([]liveHTTPObservation, error) {
	if token == "" {
		return nil, fmt.Errorf("workload API key is required")
	}
	base := strings.TrimRight(origin, "/")
	modelID, _, err := waitForLiveModelList(ctx, client, base, token)
	if err != nil {
		return nil, err
	}
	var observations []liveHTTPObservation
	var failures error
	for _, stream := range []bool{false, true} {
		// Reasoning and the final answer share the output budget. The first live
		// stream exhausted 512 tokens; pin sampling for both forms and leave more
		// room without retrying failures or accepting truncated completions.
		body, err := json.Marshal(map[string]any{
			"model": modelID, "messages": []map[string]string{{"role": "user", "content": "What is 2 plus 2? Give a short answer."}},
			"max_tokens": 2048, "stream": stream, "seed": 42,
			"temperature": 1.0, "top_p": 0.95, "top_k": 20, "min_p": 0.0,
			"presence_penalty": 1.5, "repetition_penalty": 1.0,
			"chat_template_kwargs": map[string]bool{"enable_thinking": true},
		})
		if err != nil {
			return observations, fmt.Errorf("construct reasoning payload")
		}
		req, err := http.NewRequest(http.MethodPost, base+"/v1/chat/completions", bytes.NewReader(body))
		if err != nil {
			return observations, fmt.Errorf("construct reasoning request")
		}
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Content-Type", "application/json")
		var obs liveHTTPObservation
		if stream {
			obs, err = assertLiveChatSSEMode(ctx, client, req, true)
		} else {
			obs, err = assertLiveReasoningCompletion(ctx, client, req)
		}
		if err != nil {
			failures = errors.Join(failures, err)
		}
		observations = append(observations, obs)
	}
	return observations, failures
}
