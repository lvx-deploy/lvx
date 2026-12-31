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
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestRunnerMonitorLifetime(t *testing.T) {
	dir := t.TempDir()
	w := &workWindow{path: filepath.Join(dir, "work-window.json"), logf: t.Logf, record: windowRecord{RunID: "original", Active: true}}
	b := workloadBudget{window: w}
	stop := w.startMonitor(liveAWSProject{Region: "us-east-2"})
	b.observeAccess(errReadExpired)
	if err := b.sealWindow(); err != nil {
		stop()
		t.Fatal(err)
	}
	read := func() runnerHeartbeat {
		path := filepath.Join(dir, "heartbeat.json")
		data, err := os.ReadFile(path)
		var r runnerHeartbeat
		if err != nil || json.Unmarshal(data, &r) != nil || r.At.IsZero() || r.RunID != "original" || r.Region != "us-east-2" {
			t.Fatalf("missing pulse %v", err)
		}
		if info, _ := os.Stat(path); info.Mode().Perm() != 0600 {
			t.Fatal("heartbeat must be private")
		}
		return r
	}
	before := read()
	stop()
	after := read()
	if before.Finished || !after.Finished || after.Access != "sign-in required" || after.At.Before(before.At) {
		t.Fatal("bad heartbeat lifetime")
	}
}

func TestRunnerMonitorSSOExpiry(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("HOME", dir)
	cfg := filepath.Join(dir, "config")
	t.Setenv("AWS_CONFIG_FILE", cfg)
	if err := os.WriteFile(cfg, []byte("[profile test]\nsso_session = sample\nsso_account_id = 123456789012\nsso_role_name = test\n[sso-session sample]\nsso_region = us-east-1\nsso_start_url = https://example.invalid\n"), 0600); err != nil {
		t.Fatal(err)
	}
	path := ssoCachePath("test")
	if path == "" || !strings.HasPrefix(path, dir+"/") || ssoCachePath("unknown") != "" {
		t.Fatalf("unexpected cache selection")
	}
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("{\"accessToken\":\"private\",\"expiresAt\":\"2026-11-20T10:00:00UTC\"}"), 0600); err != nil {
		t.Fatal(err)
	}
	at := cachedSSOExpiry(path)
	if at == nil || at.Format(time.RFC3339) != "2026-11-20T10:00:00Z" {
		t.Fatal("expiry missing")
	}
	if err := os.Chmod(path, 0644); err != nil || cachedSSOExpiry(path) != nil {
		t.Fatal("trusted public token file")
	}
}

func TestRunnerMonitorEvents(t *testing.T) {
	dir := t.TempDir()
	events := campaignEvents{}
	r := campaignResult{Setup: "PASS", Phases: []campaignPhase{{Name: phaseImages, Rows: []string{"a", "b"}, Status: "IN PROGRESS"}}}
	for _, status := range []string{"IN PROGRESS", "IN PROGRESS", "PASS"} {
		r.Phases[0].Status = status
		if err := events.record(dir, r); err != nil {
			t.Fatal(err)
		}
	}
	data, err := os.ReadFile(filepath.Join(dir, "progress.jsonl"))
	if err != nil || strings.Count(string(data), "\n") != 2 || !strings.Contains(string(data), "RUNNING") || !strings.Contains(string(data), "PASS") {
		t.Fatal("missing or duplicate transitions")
	}
}
