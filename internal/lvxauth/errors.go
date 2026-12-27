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
	"strconv"
)

const (
	errTypeAuthentication      = "authentication_error"
	errTypeRateLimit           = "rate_limit_error"
	errTypePreAuthRateLimit    = "pre_auth_rate_limit_error"
	errTypeFailedAuthRateLimit = "failed_auth_rate_limit_error"
	errTypeRequestTooLarge     = "request_too_large_error"
	errTypeOverloaded          = "overloaded_error"
)

type errorBody struct {
	Error errorDetail `json:"error"`
}

type errorDetail struct {
	Message string `json:"message"`
	Type    string `json:"type"`
}

func writeAuthError(w http.ResponseWriter, status int, message, errType string, retryAfterSec int) {
	w.Header().Set("Content-Type", "application/json")
	if retryAfterSec > 0 {
		w.Header().Set("Retry-After", strconv.Itoa(retryAfterSec))
	}
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(errorBody{
		Error: errorDetail{Message: message, Type: errType},
	})
}

func writeUnauthorized(w http.ResponseWriter) {
	writeAuthError(w, http.StatusUnauthorized, "Missing or invalid API key", errTypeAuthentication, 0)
}

func writeRateLimited(w http.ResponseWriter, retryAfterSec int) {
	writeAuthError(w, http.StatusTooManyRequests, "Rate limit exceeded", errTypeRateLimit, retryAfterSec)
}

func writePreAuthRateLimited(w http.ResponseWriter, retryAfterSec int) {
	writeAuthError(w, http.StatusTooManyRequests, "Too many requests from this client", errTypePreAuthRateLimit, retryAfterSec)
}

func writeFailedAuthRateLimited(w http.ResponseWriter, retryAfterSec int) {
	writeAuthError(w, http.StatusTooManyRequests, "Too many failed authentication attempts from this client", errTypeFailedAuthRateLimit, retryAfterSec)
}

func writeRequestTooLarge(w http.ResponseWriter) {
	writeAuthError(w, http.StatusRequestEntityTooLarge, "Request body too large", errTypeRequestTooLarge, 0)
}

func writeOverloaded(w http.ResponseWriter) {
	w.Header().Set("Retry-After", overloadedRetryAfterSec)
	writeAuthError(w, http.StatusServiceUnavailable, "Service temporarily overloaded", errTypeOverloaded, 0)
}
