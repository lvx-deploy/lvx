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
	"io"
	"regexp"
	"strconv"
	"time"

	"lvx-deploy/internal/defaults"
	"lvx-deploy/internal/types/common"
)

type workloadUsageExpectation struct {
	ServiceID, EndpointID, KeyID, Route, Method string
	Stream                                      bool
}

// waitForWorkloadUsage verifies the three successful fixture requests and
// scans every returned event for known private values without exporting logs.
func waitForWorkloadUsage(ctx context.Context, runner liveProcessRunner, scope liveInventoryScope, serviceID string, since time.Time, expected []workloadUsageExpectation, privateValues []string, interval time.Duration) error {
	if _, ok := ctx.Deadline(); !ok {
		return fmt.Errorf("usage review requires a deadline")
	}
	if runner == nil || validateLiveComponentID(common.ComponentKindService, serviceID) != nil || len(expected) == 0 || since.IsZero() || interval <= 0 {
		return fmt.Errorf("usage review requires a bounded service and expected requests")
	}
	for _, want := range expected {
		if want.ServiceID != serviceID || validateLiveComponentID(common.ComponentKindEndpoint, want.EndpointID) != nil || validateLiveComponentID(common.ComponentKindKey, want.KeyID) != nil || want.EndpointID != expected[0].EndpointID || want.KeyID != expected[0].KeyID {
			return fmt.Errorf("usage review requires matching service, endpoint and key identities")
		}
	}
	base, err := liveAWSInventoryBaseArgs(scope)
	if err != nil {
		return fmt.Errorf("usage review requires a valid AWS scope")
	}
	group := defaults.CloudWatchServiceUsageLogGroup(scope.ProjectID, serviceID)
	for {
		args := []string{"logs", "filter-log-events", "--log-group-name", group, "--start-time", strconv.FormatInt(since.UnixMilli(), 10), "--output", "json"}
		args = append(args, base...)
		output, err := runner.Run(ctx, "aws", args...)
		if err != nil {
			return fmt.Errorf("could not retrieve usage events")
		}
		var decoded struct {
			Events []struct {
				Message string `json:"message"`
			} `json:"events"`
		}
		if json.Unmarshal(output, &decoded) != nil || decoded.Events == nil {
			return fmt.Errorf("usage event response was incomplete")
		}
		matched := make([]bool, len(expected))
		for _, event := range decoded.Events {
			if err := validateWorkloadLogPrivacy(event.Message, privateValues); err != nil {
				return err
			}
			if err := validateWorkloadUsagePrivacy([]byte(event.Message), expected[0]); err != nil {
				return err
			}
			for i, want := range expected {
				if !matched[i] && validateWorkloadUsageEvent([]byte(event.Message), want) == nil {
					matched[i] = true
					break
				}
			}
		}
		complete := true
		for _, found := range matched {
			complete = complete && found
		}
		if complete {
			return nil
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("expected usage events did not arrive before the deadline")
		case <-time.After(interval):
		}
	}
}

func validateWorkloadUsagePrivacy(raw []byte, want workloadUsageExpectation) error {
	var event struct {
		Event             string `json:"event"`
		RequestID         string `json:"request_id"`
		RequestBytes      *int64 `json:"request_bytes"`
		ResponseBytes     *int64 `json:"response_bytes"`
		TTFTMs            *int64 `json:"ttft_ms"`
		FinishReason      string `json:"finish_reason"`
		CachedInputTokens *int64 `json:"cached_input_tokens"`
		ReasoningTokens   *int64 `json:"reasoning_tokens"`
		Timestamp         string `json:"timestamp"`
		ServiceID         string `json:"service_id"`
		EndpointID        string `json:"endpoint_id"`
		KeyID             string `json:"key_id"`
		Method            string `json:"method"`
		Route             string `json:"route"`
		Status            int    `json:"status"`
		DurationMs        *int64 `json:"duration_ms"`
		TTFBMs            *int64 `json:"ttfb_ms"`
		Stream            *bool  `json:"stream"`
		InputTokens       *int64 `json:"input_tokens"`
		OutputTokens      *int64 `json:"output_tokens"`
		TotalTokens       *int64 `json:"total_tokens"`
		Error             string `json:"error"`
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&event) != nil || decoder.Decode(new(any)) != io.EOF {
		return fmt.Errorf("usage event did not match the privacy-safe schema")
	}
	if event.Event != "inference_request" || event.ServiceID != want.ServiceID || (event.EndpointID != "" && event.EndpointID != want.EndpointID) || (event.KeyID != "" && event.KeyID != want.KeyID) || (event.Method != "GET" && event.Method != "POST") || (event.Route != "/v1/models" && event.Route != "/v1/chat/completions" && event.Route != "other") || event.Status < 100 || event.Status > 599 || event.DurationMs == nil || *event.DurationMs < 0 || event.Stream == nil {
		return fmt.Errorf("usage event contained unexpected identity or request metadata")
	}
	allowedErrors := map[string]bool{"": true, "unauthorized": true, "rate_limited": true, "pre_auth_rate_limited": true, "failed_auth_rate_limited": true, "no_route": true, "request_too_large": true, "overloaded": true, "upstream_error": true, "upstream_timeout": true, "client_disconnected": true}
	if !allowedErrors[event.Error] {
		return fmt.Errorf("usage event contained an unexpected error category")
	}
	if _, err := time.Parse(time.RFC3339Nano, event.Timestamp); err != nil {
		return fmt.Errorf("usage event timestamp is invalid")
	}
	if !regexp.MustCompile(`^req-[0-9a-f]{32}$`).MatchString(event.RequestID) || event.RequestBytes == nil || event.ResponseBytes == nil {
		return fmt.Errorf("usage event has invalid request metadata")
	}
	switch event.FinishReason {
	case "", "stop", "length", "tool_calls", "content_filter", "function_call", "other":
	default:
		return fmt.Errorf("usage event has invalid finish reason")
	}
	if event.TTFTMs != nil && (event.TTFBMs == nil || *event.TTFTMs < *event.TTFBMs || *event.TTFTMs > *event.DurationMs) {
		return fmt.Errorf("usage event has invalid timing")
	}
	for _, value := range []*int64{event.TTFBMs, event.InputTokens, event.OutputTokens, event.TotalTokens, event.RequestBytes, event.ResponseBytes, event.TTFTMs, event.CachedInputTokens, event.ReasoningTokens} {
		if value != nil && *value < 0 {
			return fmt.Errorf("usage event has an invalid counter")
		}
	}
	return nil
}

// validateWorkloadUsageEvent only handles expected successful fixture requests.
// A strict schema and exact identity/route checks prevent bodies, tokens, hosts,
// client addresses and unknown nested fields from being copied to evidence.
func validateWorkloadUsageEvent(raw []byte, want workloadUsageExpectation) error {
	var event struct {
		Event             string `json:"event"`
		RequestID         string `json:"request_id"`
		RequestBytes      *int64 `json:"request_bytes"`
		ResponseBytes     *int64 `json:"response_bytes"`
		TTFTMs            *int64 `json:"ttft_ms"`
		FinishReason      string `json:"finish_reason"`
		CachedInputTokens *int64 `json:"cached_input_tokens"`
		ReasoningTokens   *int64 `json:"reasoning_tokens"`
		Timestamp         string `json:"timestamp"`
		ServiceID         string `json:"service_id"`
		EndpointID        string `json:"endpoint_id"`
		KeyID             string `json:"key_id"`
		Method            string `json:"method"`
		Route             string `json:"route"`
		Status            int    `json:"status"`
		DurationMs        *int64 `json:"duration_ms"`
		TTFBMs            *int64 `json:"ttfb_ms"`
		Stream            *bool  `json:"stream"`
		InputTokens       *int64 `json:"input_tokens"`
		OutputTokens      *int64 `json:"output_tokens"`
		TotalTokens       *int64 `json:"total_tokens"`
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&event) != nil || decoder.Decode(new(any)) != io.EOF {
		return fmt.Errorf("usage event did not match the expected privacy-safe schema")
	}
	if event.Event != "inference_request" || event.ServiceID != want.ServiceID || event.EndpointID != want.EndpointID || event.KeyID != want.KeyID || event.Route != want.Route || event.Method != want.Method || event.Status != 200 || event.Stream == nil || *event.Stream != want.Stream || event.DurationMs == nil || *event.DurationMs < 0 {
		return fmt.Errorf("usage event did not match the expected request identity and outcome")
	}
	if _, err := time.Parse(time.RFC3339Nano, event.Timestamp); err != nil {
		return fmt.Errorf("usage event timestamp is invalid")
	}
	if !regexp.MustCompile(`^req-[0-9a-f]{32}$`).MatchString(event.RequestID) || event.RequestBytes == nil || event.ResponseBytes == nil {
		return fmt.Errorf("usage event has invalid request metadata")
	}
	switch event.FinishReason {
	case "", "stop", "length", "tool_calls", "content_filter", "function_call", "other":
	default:
		return fmt.Errorf("usage event has invalid finish reason")
	}
	if event.TTFTMs != nil && (event.TTFBMs == nil || *event.TTFTMs < *event.TTFBMs || *event.TTFTMs > *event.DurationMs) {
		return fmt.Errorf("usage event has invalid timing")
	}
	for _, value := range []*int64{event.TTFBMs, event.InputTokens, event.OutputTokens, event.TotalTokens, event.RequestBytes, event.ResponseBytes, event.TTFTMs, event.CachedInputTokens, event.ReasoningTokens} {
		if value != nil && *value < 0 {
			return fmt.Errorf("usage event has an invalid counter")
		}
	}
	return nil
}
