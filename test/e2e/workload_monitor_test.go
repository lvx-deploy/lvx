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
	"errors"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/credentials/ssocreds"
)

// This file is informational only. Neither recovery nor cost controls read it.
// Never serialize the profile, command output, raw errors or AWS credentials.
type runnerHeartbeat struct {
	RunID, Region, Access string
	At, Checked           time.Time
	SSOExpires            *time.Time
	Finished              bool
}

type runnerMonitor struct {
	mu     sync.Mutex
	beat   runnerHeartbeat
	dir    string
	warned sync.Once
	logf   func(string, ...any)
}

// Resolve only this profile's local cache. The SSO token is distinct from
// cached role credentials and is not proof of successful renewal.
func ssoCachePath(profile string) string {
	if profile == "" {
		return ""
	}
	cfg, err := config.LoadSharedConfigProfile(context.Background(), profile, func(o *config.LoadSharedConfigOptions) {
		o.CredentialsFiles = []string{}
		if path := os.Getenv("AWS_CONFIG_FILE"); path != "" {
			o.ConfigFiles = []string{path}
		}
	})
	if err != nil {
		return ""
	}
	key := cfg.SSOSessionName
	if key == "" {
		key = cfg.SSOStartURL
	}
	if key == "" {
		return ""
	}
	path, _ := ssocreds.StandardCachedTokenFilepath(key)
	return path
}

func cachedSSOExpiry(path string) *time.Time {
	if path == "" {
		return nil
	}
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0077 != 0 || info.Size() > 64<<10 {
		return nil
	}
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer f.Close()
	var item struct{ ExpiresAt string }
	if json.NewDecoder(io.LimitReader(f, 64<<10)).Decode(&item) != nil {
		return nil
	}
	at, err := time.Parse(time.RFC3339, strings.Replace(item.ExpiresAt, "UTC", "Z", 1))
	if err != nil {
		return nil
	}
	return &at
}

func (b workloadBudget) observeAccess(err error) {
	if b.window == nil || b.window.observer == nil {
		return
	}
	m := b.window.observer
	m.mu.Lock()
	defer m.mu.Unlock()
	m.beat.Checked = time.Now().UTC()
	switch {
	case err == nil:
		m.beat.Access = "verified"
	case errors.Is(err, errReadExpired), errors.Is(err, errCampaignSSO), errors.Is(err, errActiveExpired):
		m.beat.Access = "sign-in required"
	default:
		m.beat.Access = "check failed"
	}
}

func (m *runnerMonitor) publish(at time.Time, expires *time.Time, finished bool) {
	m.mu.Lock()
	rec := m.beat
	m.mu.Unlock()
	rec.At, rec.SSOExpires, rec.Finished = at.UTC(), expires, finished
	if err := writeWindowFile(filepath.Join(m.dir, "heartbeat.json"), rec, false); err != nil {
		m.warned.Do(func() { m.logf("Cannot update the private runner heartbeat. Check the runner log.") })
	}
}

// Use the runner lifetime, independent of work cancellation and the cleanup reserve.
func (w *workWindow) startMonitor(project liveAWSProject) func() {
	m := &runnerMonitor{dir: filepath.Dir(w.path), logf: w.logf}
	w.mu.Lock()
	m.beat = runnerHeartbeat{RunID: w.record.RunID, Region: project.Region, Checked: time.Now().UTC(), Access: "verified"}
	w.observer = m
	w.mu.Unlock()
	stop, done := make(chan struct{}), make(chan struct{})
	path := ssoCachePath(project.Profile)
	expiry := cachedSSOExpiry(path)
	m.publish(time.Now(), expiry, false)
	go func() {
		defer close(done)
		tick := time.NewTicker(5 * time.Second)
		defer tick.Stop()
		for {
			select {
			case <-stop:
				m.publish(time.Now(), expiry, true)
				return
			case <-tick.C:
				expiry = cachedSSOExpiry(path)
				m.publish(time.Now(), expiry, false)
			}
		}
	}()
	return func() { close(stop); <-done }
}

// Capture transitions only after a successful campaign save. Old phases from
// a prior invocation are already present in its own event stream.
type campaignEvents map[string]string

func (events campaignEvents) record(dir string, r campaignResult) error {
	emit := func(key, name, status string) error {
		if status == "" || status == "NOT RUN" || events[key] == status {
			return nil
		}
		if status == "IN PROGRESS" {
			if err := recoveryEvent(dir, name, "RUNNING"); err != nil {
				return err
			}
		} else if events[key] != "" {
			if err := recoveryEvent(dir, name, status); err != nil {
				return err
			}
		}
		events[key] = status
		return nil
	}
	if err := emit("setup", "network setup", r.Setup); err != nil {
		return err
	}
	for i, p := range r.Phases {
		if err := emit(strconv.Itoa(i), p.Name+" "+strings.Join(p.Rows, ","), p.Status); err != nil {
			return err
		}
	}
	return emit("teardown", "project teardown", r.Teardown)
}
