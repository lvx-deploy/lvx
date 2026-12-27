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
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
)

func TestWorkloadTextOnlyAPIRequiresClearRejection(t *testing.T) {
	for _, tc := range []struct {
		name        string
		mediaStatus int
		body        string
		fail        bool
	}{
		{"rejected", 400, `{"error":{"message":"unsupported media"}}`, false},
		{"accepted", 200, `{"object":"chat.completion","choices":[]}`, true},
		{"server error", 500, `{"error":{"message":"error"}}`, true},
		{"no message", 400, `{"error":{}}`, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			calls := 0
			client := liveHTTPDoerFunc(func(r *http.Request) (*http.Response, error) {
				calls++
				if r.Header.Get("Authorization") != "Bearer private-token" {
					t.Fatal("missing authorization")
				}
				status, body := tc.mediaStatus, tc.body
				if calls == 1 {
					status = 200
					body = `{"object":"chat.completion","choices":[{"message":{"role":"assistant","content":"hello"}}]}`
				}
				return &http.Response{StatusCode: status, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(body))}, nil
			})
			observations, err := assertWorkloadTextOnlyAPI(context.Background(), client, "http://api.example", "private-token", "model", "http://controlled.example/probe", true)
			if (err != nil) != tc.fail {
				t.Fatalf("unexpected result: %v", err)
			}
			if !tc.fail && (calls != 5 || len(observations) != 5) {
				t.Fatalf("missing media cases: %d", calls)
			}
			if strings.Contains(fmt.Sprint(observations), "private-token") {
				t.Fatal("secret in observation")
			}
		})
	}
}
