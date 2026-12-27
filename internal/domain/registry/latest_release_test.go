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

package registry

import (
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
)

func TestLatestReleaseDiscovery(t *testing.T) {
	cases := []struct {
		name, body, want string
		status           int
	}{
		{"stable", `{"tag_name":"v1.2.3","draft":false,"prerelease":false}`, "v1.2.3", 200},
		{"bare", `{"tag_name":"1.2.3"}`, "v1.2.3", 200},
		{"draft", `{"tag_name":"v1.2.3","draft":true}`, "", 200},
		{"prerelease", `{"tag_name":"v1.2.3","prerelease":true}`, "", 200},
		{"suffix", `{"tag_name":"v1.2.3-rc1"}`, "", 200},
		{"malformed", `{"tag_name":"v1.2"}`, "", 200},
		{"empty", `{"tag_name":""}`, "", 200},
		{"invalid json", `{`, "", 200},
		{"not found", `secret error body`, "", 404},
		{"rate limit", `secret error body`, "", 403},
		{"too many requests", `secret error body`, "", 429},
		{"server error", `secret error body`, "", 500},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			client := &http.Client{Transport: releaseTransport{status: tc.status, body: tc.body}}
			capture := NewWireCapture()
			got, err := resolveLatestReleaseURL("https://example.test", client, capture)
			if tc.want != "" && (err != nil || got != tc.want) {
				t.Fatalf("got %q, %v", got, err)
			}
			if tc.want == "" && (err == nil || strings.Contains(err.Error(), "secret error body")) {
				t.Fatalf("got %q, %v", got, err)
			}
			if len(capture.Exchanges()) != 1 || string(capture.Exchanges()[0].Body) != tc.body {
				t.Fatalf("capture = %+v", capture.Exchanges())
			}
		})
	}
}

type failingTransport struct{}

func (failingTransport) RoundTrip(*http.Request) (*http.Response, error) {
	return nil, errors.New("network unavailable")
}
func TestLatestReleaseTransportFailure(t *testing.T) {
	_, err := resolveLatestReleaseURL("https://example.test", &http.Client{Transport: failingTransport{}}, nil)
	if err == nil || !strings.Contains(err.Error(), "network unavailable") {
		t.Fatalf("error = %v", err)
	}
}

type releaseTransport struct {
	status int
	body   string
}

func (r releaseTransport) RoundTrip(*http.Request) (*http.Response, error) {
	return &http.Response{StatusCode: r.status, Body: io.NopCloser(strings.NewReader(r.body)), Header: make(http.Header)}, nil
}
