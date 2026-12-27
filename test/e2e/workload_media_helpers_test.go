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
	"net/url"
	"strings"
)

// assertWorkloadTextOnlyAPI verifies shapes only. The caller must independently
// inspect a controlled URL receiver to establish that no remote fetch occurred.
// Neither request payloads nor server errors are retained in observations.
func assertWorkloadTextOnlyAPI(ctx context.Context, client liveHTTPDoer, origin, token, model, probeURL string, disableThinking bool) ([]liveHTTPObservation, error) {
	parsed, err := url.Parse(probeURL)
	if err != nil || parsed.Scheme != "http" || parsed.Hostname() == "" || parsed.User != nil || parsed.RawQuery != "" || parsed.Fragment != "" || token == "" || model == "" {
		return nil, fmt.Errorf("text-only check requires a controlled HTTP probe URL and authenticated model")
	}
	cases := []struct {
		name    string
		content any
		accept  bool
	}{
		{"text array", []map[string]any{{"type": "text", "text": "Reply with a short greeting."}}, true},
		{"image URL", []map[string]any{{"type": "text", "text": "Describe this."}, {"type": "image_url", "image_url": map[string]string{"url": probeURL + "/image"}}}, false},
		{"audio URL", []map[string]any{{"type": "text", "text": "Describe this."}, {"type": "audio_url", "audio_url": map[string]string{"url": probeURL + "/audio"}}}, false},
		{"input audio", []map[string]any{{"type": "input_audio", "input_audio": map[string]string{"data": "UklGRg==", "format": "wav"}}}, false},
		{"video URL", []map[string]any{{"type": "text", "text": "Describe this."}, {"type": "video_url", "video_url": map[string]string{"url": probeURL + "/video"}}}, false},
	}
	observations := make([]liveHTTPObservation, 0, len(cases))
	for _, check := range cases {
		payloadFields := map[string]any{"model": model, "messages": []map[string]any{{"role": "user", "content": check.content}}, "max_tokens": 32, "stream": false}
		if disableThinking {
			payloadFields["chat_template_kwargs"] = map[string]bool{"enable_thinking": false}
		}
		payload, err := json.Marshal(payloadFields)
		if err != nil {
			return observations, fmt.Errorf("construct text-only request")
		}
		request, err := http.NewRequest(http.MethodPost, strings.TrimRight(origin, "/")+"/v1/chat/completions", bytes.NewReader(payload))
		if err != nil {
			return observations, fmt.Errorf("construct text-only request")
		}
		request.Header.Set("Authorization", "Bearer "+token)
		request.Header.Set("Content-Type", "application/json")
		if check.accept {
			observation, err := assertLiveChatCompletion(ctx, client, request)
			observations = append(observations, observation)
			if err != nil {
				return observations, fmt.Errorf("%s was not accepted: %w", check.name, err)
			}
			continue
		}
		response, observation, err := executeLiveHTTPRequest(ctx, client, request)
		if err != nil {
			return observations, fmt.Errorf("%s request failed", check.name)
		}
		body, readErr := readBoundedLiveHTTPBody(response.Body)
		response.Body.Close()
		var decoded struct {
			Error struct {
				Message string `json:"message"`
			} `json:"error"`
		}
		if response.StatusCode < 400 || response.StatusCode >= 500 || readErr != nil || json.Unmarshal(body, &decoded) != nil || strings.TrimSpace(decoded.Error.Message) == "" {
			return observations, fmt.Errorf("%s did not receive a clear client-error response", check.name)
		}
		observation.Shape = "client error; body not retained"
		observations = append(observations, observation)
	}
	return observations, nil
}
