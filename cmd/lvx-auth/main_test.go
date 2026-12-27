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

package main

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

func TestSidecarReloadsFileAllowlistOnSIGHUP(t *testing.T) {
	dir := t.TempDir()
	binary := filepath.Join(dir, "lvx-auth")
	buildCtx, cancelBuild := context.WithTimeout(t.Context(), 2*time.Minute)
	defer cancelBuild()
	if output, err := exec.CommandContext(buildCtx, "go", "build", "-o", binary, ".").CombinedOutput(); err != nil {
		t.Fatalf("build lvx-auth: %v\n%s", err, output)
	}

	const modelList = `{"object":"list","data":[{"id":"test-model"}]}`
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/models" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, modelList)
	}))
	defer upstream.Close()

	config := filepath.Join(dir, "allowlist.json")
	writeAllowlist := func(revision int, token string) {
		t.Helper()
		body := fmt.Sprintf(`{
			"service_id": "srv-local",
			"revision": %d,
			"endpoints": [{
				"endpoint_id": "ept-local",
				"path_prefix": "/",
				"require_auth": true,
				"keys": [{"key_id": "key-local", "token": %q, "rate_limit_per_min": 60}]
			}]
		}`, revision, token)
		if err := os.WriteFile(config, []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
	}
	writeAllowlist(1, "original-test-token")

	ctx, stop := context.WithTimeout(t.Context(), 15*time.Second)
	defer stop()
	cmd := exec.CommandContext(ctx, binary, "--config", config, "--listen", "127.0.0.1:0",
		"--upstream", upstream.URL, "--poll-interval", "0", "--health-path", "/health")
	// The flags fully configure this file-mode process.
	cmd.Env = []string{}
	stderr, err := cmd.StderrPipe()
	if err != nil {
		t.Fatal(err)
	}
	defer stderr.Close()
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() {
		stop()
		_, _ = io.Copy(io.Discard, stderr)
		_ = cmd.Wait()
	}()

	logs := bufio.NewScanner(stderr)
	var seen []string
	waitForLog := func(prefix string) string {
		t.Helper()
		for logs.Scan() {
			line := logs.Text()
			seen = append(seen, line)
			if suffix, ok := strings.CutPrefix(line, prefix); ok {
				return suffix
			}
		}
		t.Fatalf("waiting for %q: scan error %v, context error %v\n%s", prefix, logs.Err(), ctx.Err(), strings.Join(seen, "\n"))
		return ""
	}
	addr, _, ok := strings.Cut(waitForLog("lvx-auth listening on "), " → ")
	if !ok || addr == "" {
		t.Fatalf("startup log missing bound address: %v", seen)
	}

	client := &http.Client{Timeout: 2 * time.Second}
	defer client.CloseIdleConnections()
	assertModels := func(token string, wantStatus int) {
		t.Helper()
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://"+addr+"/v1/models", nil)
		if err != nil {
			t.Fatal(err)
		}
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		resp, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		body, err := io.ReadAll(resp.Body)
		if err != nil {
			t.Fatal(err)
		}
		if resp.StatusCode != wantStatus {
			t.Fatalf("model list status = %d, want %d: %s", resp.StatusCode, wantStatus, body)
		}
		if wantStatus == http.StatusOK && string(body) != modelList {
			t.Fatalf("model list body = %q, want %q", body, modelList)
		}
	}

	assertModels("", http.StatusUnauthorized)
	assertModels("original-test-token", http.StatusOK)

	writeAllowlist(2, "rotated-test-token")
	assertModels("rotated-test-token", http.StatusUnauthorized)
	if err := cmd.Process.Signal(syscall.SIGHUP); err != nil {
		t.Fatal(err)
	}
	if revision := waitForLog("lvx-auth: reloaded allowlist (SIGHUP) revision="); revision != "2" {
		t.Fatalf("reloaded revision = %q, want 2", revision)
	}
	assertModels("original-test-token", http.StatusUnauthorized)
	assertModels("rotated-test-token", http.StatusOK)
}
