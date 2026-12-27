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
	"time"
)

func TestWorkloadContextBoundaryUsesRuntimeCountsAndChecksRejection(t *testing.T) {
	const limit = 8192
	requests := 0
	client := liveHTTPDoerFunc(func(r *http.Request) (*http.Response, error) {
		status, body := 200, `{"data":[{"id":"fixture-model"}]}`
		if r.Method == http.MethodPost {
			requests++
			var payload struct {
				Messages []struct {
					Content string `json:"content"`
				} `json:"messages"`
			}
			if json.NewDecoder(r.Body).Decode(&payload) != nil || len(payload.Messages) != 1 {
				t.Fatal("invalid synthetic request")
			}
			count := len(payload.Messages[0].Content)/2 + 20
			if count+16 > limit {
				status, body = 400, `{"error":{"message":"maximum context length exceeded"}}`
			} else {
				body = fmt.Sprintf(`{"usage":{"prompt_tokens":%d}}`, count)
			}
		}
		return &http.Response{StatusCode: status, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(body))}, nil
	})
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	count, err := assertWorkloadContextBoundary(ctx, client, "https://fixture.invalid", "fixture-private-key", limit, false, nil)
	if err != nil || count < limit-80 || count+16 > limit || requests > 18 {
		t.Fatalf("tokens=%d requests=%d err=%v", count, requests, err)
	}
}
