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
	"fmt"
	"net/http"
	"strings"
)

// assertWorkloadContextBoundary uses runtime-reported prompt token counts,
// including chat-template overhead. It does not estimate tokens from bytes.
// The model ID and synthetic prompt are kept in memory and never logged.
func assertWorkloadContextBoundary(ctx context.Context, client liveHTTPDoer, origin, token string, limit int, disableThinking bool, privateOutputs *[]string) (int, error) {
	if _, ok := ctx.Deadline(); !ok || token == "" || limit < 128 || limit > 32768 {
		return 0, fmt.Errorf("context probe requires a deadline, credential and bounded context")
	}
	base := strings.TrimRight(origin, "/")
	modelID, _, err := waitForLiveModelList(ctx, client, base, token)
	if err != nil {
		return 0, err
	}
	lo, hi, near, sawOver := 1, limit*2, 0, false
	for attempt := 0; attempt < 18 && lo <= hi; attempt++ {
		words := lo + (hi-lo)/2
		payload := map[string]any{"model": modelID, "messages": []map[string]string{{"role": "user", "content": strings.Repeat("x ", words)}}, "max_tokens": 16, "stream": false}
		if disableThinking {
			payload["chat_template_kwargs"] = map[string]bool{"enable_thinking": false}
		}
		body, err := json.Marshal(payload)
		if err != nil {
			return 0, fmt.Errorf("construct context probe")
		}
		req, err := http.NewRequest(http.MethodPost, base+"/v1/chat/completions", bytes.NewReader(body))
		if err != nil {
			return 0, fmt.Errorf("construct context request")
		}
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Content-Type", "application/json")
		response, _, err := executeLiveHTTPRequest(ctx, client, req)
		if err != nil {
			return 0, err
		}
		data, err := readBoundedLiveHTTPBody(response.Body)
		response.Body.Close()
		if err != nil {
			return 0, err
		}
		if response.StatusCode == http.StatusBadRequest {
			var rejected struct {
				Error struct {
					Message string `json:"message"`
				} `json:"error"`
			}
			if json.Unmarshal(data, &rejected) != nil {
				return 0, fmt.Errorf("context rejection was not a structured error")
			}
			message := strings.ToLower(rejected.Error.Message)
			if !strings.Contains(message, "context") || (!strings.Contains(message, "length") && !strings.Contains(message, "token")) {
				return 0, fmt.Errorf("request was rejected for a reason other than context length")
			}
			sawOver = true
			hi = words - 1
			continue
		}
		if response.StatusCode != http.StatusOK {
			return 0, fmt.Errorf("context probe returned unexpected HTTP status")
		}
		var completion struct {
			Usage struct {
				PromptTokens *int `json:"prompt_tokens"`
			} `json:"usage"`
			Choices []struct {
				Message struct {
					Content string `json:"content"`
				} `json:"message"`
			} `json:"choices"`
		}
		if json.Unmarshal(data, &completion) != nil || completion.Usage.PromptTokens == nil || *completion.Usage.PromptTokens <= 0 || *completion.Usage.PromptTokens+16 > limit {
			return 0, fmt.Errorf("context probe did not return a valid runtime token count")
		}
		if privateOutputs != nil && len(completion.Choices) > 0 && completion.Choices[0].Message.Content != "" {
			*privateOutputs = append(*privateOutputs, completion.Choices[0].Message.Content)
		}
		count := *completion.Usage.PromptTokens
		if count > near {
			near = count
		}
		lo = words + 1
		if sawOver && near >= limit-80 {
			return near, nil
		}
	}
	if !sawOver || near < limit-80 {
		return near, fmt.Errorf("context probe did not establish both near-limit success and over-limit rejection")
	}
	return near, nil
}
