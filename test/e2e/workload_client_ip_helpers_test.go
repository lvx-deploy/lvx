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
	"net"
	"net/http"
	"strings"
)

// fetchWorkloadClientIP returns a private value for later log review, never
// for evidence output. Different proxy paths cannot establish the API's IP.
func fetchWorkloadClientIP(ctx context.Context, client liveHTTPDoer, origin string) (string, error) {
	if client == nil {
		return "", fmt.Errorf("client IP review requires an HTTP client")
	}
	probe, err := http.NewRequest(http.MethodGet, "https://checkip.amazonaws.com", nil)
	if err != nil {
		return "", fmt.Errorf("construct client IP check")
	}
	target, err := http.NewRequest(http.MethodGet, strings.TrimRight(origin, "/")+"/v1/models", nil)
	if err != nil {
		return "", fmt.Errorf("construct API route check")
	}
	p1, err1 := http.ProxyFromEnvironment(probe)
	p2, err2 := http.ProxyFromEnvironment(target)
	if err1 != nil || err2 != nil || (p1 == nil) != (p2 == nil) || (p1 != nil && p1.String() != p2.String()) {
		return "", fmt.Errorf("client IP cannot be verified across different proxy routes")
	}
	response, err := client.Do(probe.Clone(ctx))
	if err != nil || response == nil || response.Body == nil {
		return "", fmt.Errorf("client IP check failed")
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return "", fmt.Errorf("client IP check returned an unexpected status")
	}
	data, err := io.ReadAll(io.LimitReader(response.Body, 129))
	if err != nil || len(data) > 128 {
		return "", fmt.Errorf("client IP check returned an invalid response")
	}
	value := strings.TrimSpace(string(data))
	ip := net.ParseIP(value)
	if ip == nil || !ip.IsGlobalUnicast() || ip.IsPrivate() || ip.IsLoopback() {
		return "", fmt.Errorf("client IP check did not return a public address")
	}
	return value, nil
}
