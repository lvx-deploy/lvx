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
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestWriteRateLimitedRetryAfter(t *testing.T) {
	t.Parallel()
	rr := httptest.NewRecorder()
	writeRateLimited(rr, 12)
	if rr.Code != http.StatusTooManyRequests {
		t.Fatalf("status=%d", rr.Code)
	}
	if got := rr.Header().Get("Retry-After"); got != "12" {
		t.Fatalf("Retry-After=%q", got)
	}
}

func TestWritePreAuthRateLimitedDistinctType(t *testing.T) {
	t.Parallel()
	rr := httptest.NewRecorder()
	writePreAuthRateLimited(rr, 5)
	assertResponseErrorType(t, rr, errTypePreAuthRateLimit)
	if got := rr.Header().Get("Retry-After"); got != "5" {
		t.Fatalf("Retry-After=%q", got)
	}
}

func TestWriteFailedAuthRateLimitedDistinctType(t *testing.T) {
	t.Parallel()
	rr := httptest.NewRecorder()
	writeFailedAuthRateLimited(rr, 3)
	assertResponseErrorType(t, rr, errTypeFailedAuthRateLimit)
}

func assertResponseErrorType(t *testing.T, rr *httptest.ResponseRecorder, wantType string) {
	t.Helper()
	var body errorBody
	if err := json.Unmarshal(rr.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body.Error.Type != wantType {
		t.Fatalf("type=%q want %q", body.Error.Type, wantType)
	}
}
