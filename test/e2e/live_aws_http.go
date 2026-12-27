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
	"sort"
	"strings"
)

const maxLiveHTTPAssertionBodyBytes int64 = 1 << 20

type liveHTTPDoer interface {
	Do(*http.Request) (*http.Response, error)
}

// liveHTTPObservation is safe for a public evidence table: it deliberately
// excludes hostnames, query strings, headers, and response bodies.
type liveHTTPObservation struct {
	Route       string
	StatusCode  int
	ContentType string
	Shape       string
}

type liveJSONShape struct {
	RequiredFields          []string
	RequiredNonEmptyArrays  []string
	RequiredNonEmptyStrings []string
}

func assertLiveHTTPStatus(ctx context.Context, client liveHTTPDoer, request *http.Request, expectedStatus int) (liveHTTPObservation, error) {
	response, observation, err := executeLiveHTTPRequest(ctx, client, request)
	if err != nil {
		return observation, err
	}
	defer response.Body.Close()
	if response.StatusCode != expectedStatus {
		return observation, fmt.Errorf("route %s returned HTTP %d, want %d", observation.Route, response.StatusCode, expectedStatus)
	}
	observation.Shape = "status only; body not retained"
	return observation, nil
}

func assertLiveJSONResponse(ctx context.Context, client liveHTTPDoer, request *http.Request, expectedStatus int, shape liveJSONShape) (liveHTTPObservation, error) {
	response, observation, err := executeLiveHTTPRequest(ctx, client, request)
	if err != nil {
		return observation, err
	}
	defer response.Body.Close()
	if response.StatusCode != expectedStatus {
		return observation, fmt.Errorf("route %s returned HTTP %d, want %d", observation.Route, response.StatusCode, expectedStatus)
	}
	body, err := readBoundedLiveHTTPBody(response.Body)
	if err != nil {
		return observation, err
	}
	var document map[string]any
	if err := json.Unmarshal(body, &document); err != nil {
		return observation, fmt.Errorf("route %s did not return a JSON object", observation.Route)
	}
	if err := assertLiveJSONShape(document, shape); err != nil {
		return observation, fmt.Errorf("route %s response shape: %w", observation.Route, err)
	}
	observation.Shape = describeLiveJSONShape(shape)
	return observation, nil
}

func assertLiveSSEDone(ctx context.Context, client liveHTTPDoer, request *http.Request, expectedStatus int) (liveHTTPObservation, error) {
	response, observation, err := executeLiveHTTPRequest(ctx, client, request)
	if err != nil {
		return observation, err
	}
	defer response.Body.Close()
	if response.StatusCode != expectedStatus {
		return observation, fmt.Errorf("route %s returned HTTP %d, want %d", observation.Route, response.StatusCode, expectedStatus)
	}
	body, err := readBoundedLiveHTTPBody(response.Body)
	if err != nil {
		return observation, err
	}
	done := false
	for _, line := range strings.Split(string(body), "\n") {
		if strings.TrimSpace(line) == "data: [DONE]" {
			done = true
			break
		}
	}
	if !done {
		return observation, fmt.Errorf("route %s SSE response did not terminate with [DONE]", observation.Route)
	}
	observation.Shape = "SSE terminates with [DONE]"
	return observation, nil
}

// assertLiveChatSSE checks streaming shape without retaining generated text.
func assertLiveChatSSE(ctx context.Context, client liveHTTPDoer, request *http.Request) (liveHTTPObservation, error) {
	return assertLiveChatSSEMode(ctx, client, request, false)
}

func assertLiveChatSSEMode(ctx context.Context, client liveHTTPDoer, request *http.Request, requireReasoning bool) (liveHTTPObservation, error) {
	return assertLiveChatSSECapture(ctx, client, request, requireReasoning, nil)
}

// Capture is private in-memory evidence for log review; it is never included
// in observations or error strings.
func assertLiveChatSSECapture(ctx context.Context, client liveHTTPDoer, request *http.Request, requireReasoning bool, capture *string) (liveHTTPObservation, error) {
	response, observation, err := executeLiveHTTPRequest(ctx, client, request)
	if err != nil {
		return observation, err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK || observation.ContentType != "text/event-stream" {
		return observation, fmt.Errorf("chat stream returned unexpected status or content type")
	}
	body, err := readBoundedLiveHTTPBody(response.Body)
	if err != nil {
		return observation, err
	}
	content, reasoning, done := false, false, false
	finishReason := "missing"
	var generated strings.Builder
	for _, line := range strings.Split(string(body), "\n") {
		line = strings.TrimSpace(line)
		if !strings.HasPrefix(line, "data:") {
			continue
		}
		data := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
		if data == "[DONE]" {
			if done {
				return observation, fmt.Errorf("chat stream included duplicate completion markers")
			}
			done = true
			continue
		}
		if done {
			return observation, fmt.Errorf("chat stream included data after completion")
		}
		var chunk struct {
			Object  string `json:"object"`
			Choices []struct {
				Delta struct {
					Content   string `json:"content"`
					Reasoning string `json:"reasoning"`
				} `json:"delta"`
				FinishReason string `json:"finish_reason"`
			} `json:"choices"`
			Usage json.RawMessage `json:"usage"`
		}
		if json.Unmarshal([]byte(data), &chunk) != nil || chunk.Object != "chat.completion.chunk" {
			return observation, fmt.Errorf("chat stream included an invalid completion chunk")
		}
		if len(chunk.Choices) == 0 && len(chunk.Usage) > 0 && string(chunk.Usage) != "null" {
			return observation, fmt.Errorf("chat stream exposed an internal usage-only chunk")
		}
		for _, choice := range chunk.Choices {
			if choice.FinishReason != "" {
				finishReason = liveFinishReason(choice.FinishReason)
			}
			if choice.Delta.Content != "" {
				content = true
				if capture != nil {
					generated.WriteString(choice.Delta.Content)
				}
			}
			if choice.Delta.Reasoning != "" {
				reasoning = true
			}
		}
	}
	if !done || !content || (requireReasoning && (!reasoning || finishReason != "stop")) {
		return observation, fmt.Errorf("chat stream incomplete: content=%t reasoning=%t done=%t finish_reason=%s reasoning_required=%t", content, reasoning, done, finishReason, requireReasoning)
	}
	observation.Shape = "chat completion chunks, content delta, and [DONE]; no usage-only chunk"
	if requireReasoning {
		observation.Shape += "; reasoning delta present"
	}
	if capture != nil {
		*capture = generated.String()
	}
	return observation, nil
}

func assertLiveReasoningCompletion(ctx context.Context, client liveHTTPDoer, request *http.Request) (liveHTTPObservation, error) {
	response, observation, err := executeLiveHTTPRequest(ctx, client, request)
	if err != nil {
		return observation, err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return observation, fmt.Errorf("reasoning completion returned HTTP %d", response.StatusCode)
	}
	body, err := readBoundedLiveHTTPBody(response.Body)
	if err != nil {
		return observation, err
	}
	var completion struct {
		Object  string `json:"object"`
		Choices []struct {
			Message struct {
				Role      string `json:"role"`
				Content   string `json:"content"`
				Reasoning string `json:"reasoning"`
			} `json:"message"`
			FinishReason string `json:"finish_reason"`
		} `json:"choices"`
	}
	if json.Unmarshal(body, &completion) != nil || completion.Object != "chat.completion" || len(completion.Choices) == 0 {
		return observation, fmt.Errorf("reasoning completion returned an invalid completion shape")
	}
	choice := completion.Choices[0]
	role := choice.Message.Role == "assistant"
	reasoning := strings.TrimSpace(choice.Message.Reasoning) != ""
	content := strings.TrimSpace(choice.Message.Content) != ""
	finishReason := liveFinishReason(choice.FinishReason)
	if !role || !reasoning || !content || finishReason != "stop" {
		return observation, fmt.Errorf("reasoning completion incomplete: assistant=%t content=%t reasoning=%t finish_reason=%s", role, content, reasoning, finishReason)
	}
	observation.Shape = "chat completion with separate reasoning and assistant content"
	return observation, nil
}

// Response values are untrusted; only fixed labels may enter public diagnostics.
func liveFinishReason(reason string) string {
	switch reason {
	case "stop", "length", "tool_calls", "function_call", "content_filter":
		return reason
	case "":
		return "missing"
	default:
		return "unknown"
	}
}

func assertLiveChatCompletion(ctx context.Context, client liveHTTPDoer, request *http.Request) (liveHTTPObservation, error) {
	return assertLiveChatCompletionCapture(ctx, client, request, nil)
}

func assertLiveChatCompletionCapture(ctx context.Context, client liveHTTPDoer, request *http.Request, capture *string) (liveHTTPObservation, error) {
	response, observation, err := executeLiveHTTPRequest(ctx, client, request)
	if err != nil {
		return observation, err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return observation, fmt.Errorf("chat completion returned HTTP %d, want 200", response.StatusCode)
	}
	body, err := readBoundedLiveHTTPBody(response.Body)
	if err != nil {
		return observation, err
	}
	var completion struct {
		Object  string `json:"object"`
		Choices []struct {
			Message struct {
				Role    string `json:"role"`
				Content string `json:"content"`
			} `json:"message"`
		} `json:"choices"`
	}
	if json.Unmarshal(body, &completion) != nil || completion.Object != "chat.completion" || len(completion.Choices) == 0 || completion.Choices[0].Message.Role != "assistant" || strings.TrimSpace(completion.Choices[0].Message.Content) == "" {
		return observation, fmt.Errorf("chat completion lacked the expected assistant message")
	}
	if capture != nil {
		*capture = completion.Choices[0].Message.Content
	}
	observation.Shape = "chat completion with non-empty assistant content"
	return observation, nil
}

// assertLiveKeyRateLimit proves a key-specific limit, not merely any 429 such
// as a per-IP limit. The caller must first deploy a low key limit and wait for
// manifest propagation. The request count is deliberately bounded.
func assertLiveKeyRateLimit(ctx context.Context, client liveHTTPDoer, request *http.Request, maxRequests int) (liveHTTPObservation, error) {
	if maxRequests < 2 || maxRequests > 10 {
		return liveHTTPObservation{}, fmt.Errorf("rate-limit probe must contain 2 to 10 requests")
	}
	for i := 0; i < maxRequests; i++ {
		response, observation, err := executeLiveHTTPRequest(ctx, client, request)
		if err != nil {
			return observation, err
		}
		if response.StatusCode == http.StatusOK {
			response.Body.Close()
			continue
		}
		if response.StatusCode != http.StatusTooManyRequests {
			response.Body.Close()
			return observation, fmt.Errorf("rate-limit probe received unexpected HTTP %d", response.StatusCode)
		}
		body, err := readBoundedLiveHTTPBody(response.Body)
		response.Body.Close()
		if err != nil {
			return observation, err
		}
		var decoded struct {
			Error struct {
				Type string `json:"type"`
			} `json:"error"`
		}
		if json.Unmarshal(body, &decoded) != nil || decoded.Error.Type != "rate_limit_error" || response.Header.Get("Retry-After") == "" {
			return observation, fmt.Errorf("429 did not identify a key rate limit with retry guidance")
		}
		observation.Shape = "key rate limit; retry guidance present"
		return observation, nil
	}
	return liveHTTPObservation{}, fmt.Errorf("key rate limit did not trigger within the bounded probe")
}

func executeLiveHTTPRequest(ctx context.Context, client liveHTTPDoer, request *http.Request) (*http.Response, liveHTTPObservation, error) {
	if client == nil {
		return nil, liveHTTPObservation{}, fmt.Errorf("HTTP client is required")
	}
	if request == nil || request.URL == nil {
		return nil, liveHTTPObservation{}, fmt.Errorf("HTTP request and URL are required")
	}
	route := request.URL.EscapedPath()
	if route == "" {
		route = "/"
	}
	response, err := client.Do(request.Clone(ctx))
	if err != nil {
		return nil, liveHTTPObservation{Route: route}, fmt.Errorf("request to route %s failed", route)
	}
	if response == nil || response.Body == nil {
		return nil, liveHTTPObservation{Route: route}, fmt.Errorf("route %s returned no HTTP response body", route)
	}
	contentType := strings.TrimSpace(strings.Split(response.Header.Get("Content-Type"), ";")[0])
	return response, liveHTTPObservation{
		Route:       route,
		StatusCode:  response.StatusCode,
		ContentType: contentType,
	}, nil
}

func readBoundedLiveHTTPBody(body io.Reader) ([]byte, error) {
	limited, err := io.ReadAll(io.LimitReader(body, maxLiveHTTPAssertionBodyBytes+1))
	if err != nil {
		return nil, fmt.Errorf("read HTTP response for shape assertion")
	}
	if int64(len(limited)) > maxLiveHTTPAssertionBodyBytes {
		return nil, fmt.Errorf("HTTP response exceeded %d-byte assertion limit", maxLiveHTTPAssertionBodyBytes)
	}
	return limited, nil
}

func assertLiveJSONShape(document map[string]any, shape liveJSONShape) error {
	for _, field := range shape.RequiredFields {
		if _, ok := document[field]; !ok {
			return fmt.Errorf("required field %q is missing", field)
		}
	}
	for _, field := range shape.RequiredNonEmptyArrays {
		value, ok := document[field]
		if !ok {
			return fmt.Errorf("required array field %q is missing", field)
		}
		array, ok := value.([]any)
		if !ok || len(array) == 0 {
			return fmt.Errorf("field %q is not a non-empty array", field)
		}
	}
	for _, field := range shape.RequiredNonEmptyStrings {
		value, ok := document[field]
		if !ok {
			return fmt.Errorf("required string field %q is missing", field)
		}
		text, ok := value.(string)
		if !ok || strings.TrimSpace(text) == "" {
			return fmt.Errorf("field %q is not a non-empty string", field)
		}
	}
	return nil
}

func describeLiveJSONShape(shape liveJSONShape) string {
	descriptions := make([]string, 0, len(shape.RequiredFields)+len(shape.RequiredNonEmptyArrays)+len(shape.RequiredNonEmptyStrings))
	for _, field := range shape.RequiredFields {
		descriptions = append(descriptions, field+" present")
	}
	for _, field := range shape.RequiredNonEmptyArrays {
		descriptions = append(descriptions, field+" non-empty array")
	}
	for _, field := range shape.RequiredNonEmptyStrings {
		descriptions = append(descriptions, field+" non-empty string")
	}
	sort.Strings(descriptions)
	if len(descriptions) == 0 {
		return "JSON object"
	}
	return strings.Join(descriptions, "; ")
}
