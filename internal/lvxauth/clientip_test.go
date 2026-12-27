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

package lvxauth

import (
	"net/http/httptest"
	"testing"
)

func TestFirstForwardedClientIP(t *testing.T) {
	tests := []struct {
		xff  string
		want string
	}{
		{"203.0.113.10", "203.0.113.10"},
		{"203.0.113.10, 198.51.100.2", "203.0.113.10"},
		{"203.0.113.10:12345, 10.0.0.1", "203.0.113.10"},
		{"", ""},
		{"not-an-ip", ""},
	}
	for _, tc := range tests {
		if got := firstForwardedClientIP(tc.xff); got != tc.want {
			t.Fatalf("xff=%q got %q want %q", tc.xff, got, tc.want)
		}
	}
}

func TestClientIPTrustProxy(t *testing.T) {
	req := httptest.NewRequest("GET", "/", nil)
	req.RemoteAddr = "10.0.0.5:1234"
	req.Header.Set("X-Forwarded-For", "203.0.113.9, 10.0.0.1")
	if got := clientIP(req, true); got != "203.0.113.9" {
		t.Fatalf("trust proxy got %q", got)
	}
	if got := clientIP(req, false); got != "10.0.0.5" {
		t.Fatalf("no trust got %q", got)
	}
}
