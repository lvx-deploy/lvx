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
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"lvx-deploy/internal/defaults"
)

func TestCampaignPauseLifecycle(t *testing.T) {
	env := campaignEnv(t)
	specs, b, err := loadSharedRows(func(k string) string { return env[k] })
	if err != nil {
		t.Fatal(err)
	}
	for _, mode := range []string{"planned", "audit", "partial", "cleanup", "unsafe", "capture", "write", "unapproved", "staging", "claim"} {
		t.Run(mode, func(t *testing.T) {
			built := 2
			if mode == "partial" {
				built = 1
			}
			var saved campaignResult
			var setup, builds, rows, cleanup int
			a := campaignActions{
				setup: func(context.Context) error { setup++; return nil },
				build: func(ctx context.Context, batch []workloadMatrixSpec, measure measureBuildPhase) error {
					builds++
					return measure("build", []string{"general-g5"}, func() error {
						switch mode {
						case "planned":
							return nil
						case "staging":
							return errRecordedAudit
						default:
							return errBuildAudit
						}
					})
				},
				row: func(_ context.Context, s workloadMatrixSpec) (string, error) {
					if specs[rows].Row.ID != s.Row.ID {
						t.Fatal("service order changed")
					}
					rows++
					return "PASS", nil
				},
				teardown: func(context.Context) error { cleanup++; return nil },
				checkpoint: func(_ context.Context, reason string) (*campaignPause, error) {
					if mode == "unsafe" {
						return nil, errors.New("worker running")
					}
					return &campaignPause{Reason: reason, Built: built}, nil
				},
				pauseAfterBuilds: mode == "planned",
				save: func(r campaignResult) error {
					if (mode == "write" && r.Pause != nil) || (mode == "capture" && len(r.Phases) > 0 && r.Phases[0].Status == "FAIL" && r.Teardown == "NOT RUN") {
						return errors.New("disk failure")
					}
					saved = r
					return nil
				},
			}
			if mode == "unapproved" {
				a.checkpoint = nil
			}
			err := executeCampaign(t.Context(), env[envCampaignCommit], specs, b, a)
			if err == nil || rows != 0 || setup != 1 || builds != 1 {
				t.Fatal("first invocation advanced past boundary")
			}
			switch mode {
			case "unsafe", "capture", "write", "unapproved", "staging":
				if errors.Is(err, errCampaignPaused) || cleanup != 1 || saved.Pause != nil || saved.Teardown != "PASS" {
					t.Fatalf("expected automatic teardown: %v", err)
				}
				return
			}
			if !errors.Is(err, errCampaignPaused) || saved.Pause == nil || cleanup != 0 || saved.Teardown != "NOT RUN" || saved.Rows[0].Status != "NOT RUN" {
				t.Fatalf("expected durable pause: %v", err)
			}
			prior := saved
			a.previous = &prior
			a.cleanupOnly = mode == "cleanup"
			a.build = func(_ context.Context, remaining []workloadMatrixSpec, _ measureBuildPhase) error {
				builds++
				if mode != "partial" || len(remaining) != 1 || remaining[0].Row.ID != "general-g6" {
					t.Fatal("rebuilt retained images")
				}
				return nil
			}
			if mode == "claim" {
				a.save = func(campaignResult) error { return errors.New("failed claim") }
			}
			err = executeCampaign(t.Context(), env[envCampaignCommit], specs, b, a)
			if mode == "claim" {
				if err == nil || cleanup != 0 || rows != 0 || saved.Pause == nil {
					t.Fatal("changed project on failed claim")
				}
				return
			}
			if err != nil || setup != 1 || cleanup != 1 || saved.Teardown != "PASS" || saved.Pause != nil {
				t.Fatalf("bad continuation: %v", err)
			}
			if mode == "cleanup" && rows != 0 || mode != "cleanup" && rows != 2 || builds != 3-built {
				t.Fatalf("unexpected work: %d builds, %d rows", builds, rows)
			}
			if mode != "planned" && saved.Phases[0].Status != "FAIL" {
				t.Fatal("lost original audit failure")
			}
		})
	}
}

func TestCampaignPauseBinding(t *testing.T) {
	env := campaignEnv(t)
	specs, b, err := loadSharedRows(func(k string) string { return env[k] })
	if err != nil {
		t.Fatal(err)
	}
	dir, project := t.TempDir(), t.TempDir()
	for _, name := range []string{defaults.PlanFileName, defaults.StateFileName} {
		if err := os.WriteFile(filepath.Join(project, name), []byte("private"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	lock, err := lockCampaignProject(project)
	if err != nil {
		t.Fatal(err)
	}
	defer lock.Close()
	if other, err := lockCampaignProject(project); err == nil {
		other.Close()
		t.Fatal("second runner entered")
	}
	c := sharedWorkloadProject{budget: b, concurrency: 2}
	c.project = liveAWSProject{Dir: project, ProjectID: "prj-test1234", Profile: "private-profile", Region: "us-east-1", AccountID: "123456789012"}
	c.commit = []byte(env[envCampaignCommit])
	c.cliHash, c.sidecarHash = "cli", "sidecar"
	binding, err := campaignBinding(c.project, dir)
	if err != nil {
		t.Fatal(err)
	}
	r := campaignResult{Setup: "PASS", Builds: "FAIL", Teardown: "NOT RUN", BuildConcurrency: 2, ManifestSHA256: specs[0].ManifestSHA256, Commit: string(c.commit), CLIHash: c.cliHash, SidecarHash: c.sidecarHash,
		Pause: &campaignPause{Built: 2, NAT: "nat-1", Reason: "audit failed", Binding: binding, At: b.Started.Add(-30 * 24 * time.Hour)}}
	for _, spec := range specs {
		r.Rows = append(r.Rows, workloadResult{ID: spec.Row.ID, Status: "NOT RUN"})
	}
	if err := r.save(dir); err != nil {
		t.Fatal(err)
	}
	prior, err := c.readPause(dir, specs)
	if err != nil {
		t.Fatal(err)
	}
	archived, err := os.ReadFile(filepath.Join(dir, prior.PreviousAttempt, "prior-campaign.json"))
	if err != nil || strings.Contains(string(archived), "private") || strings.Contains(string(archived), c.project.AccountID) {
		t.Fatal("missing or unsafe archived result")
	}
	reject := func() {
		t.Helper()
		if _, err := c.readPause(dir, specs); err == nil {
			t.Fatal("unexpected continuation")
		}
	}
	c.budget.Started = r.Pause.At
	reject()
	c.budget = b
	c.project.Profile = "changed"
	reject()
	c.project.Profile = "private-profile"
	c.sidecarHash = "changed"
	reject()
	c.sidecarHash = "sidecar"
	slices.Reverse(specs)
	reject()
	slices.Reverse(specs)
	if err := os.WriteFile(filepath.Join(project, defaults.StateFileName), []byte("drift"), 0600); err != nil {
		t.Fatal(err)
	}
	reject()
	if err := os.WriteFile(filepath.Join(project, defaults.StateFileName), []byte("private"), 0600); err != nil {
		t.Fatal(err)
	}
	r.Pause = nil
	if err := r.save(dir); err != nil {
		t.Fatal(err)
	}
	reject()
}

type idleInventoryRunner struct{ bad string }

func (f idleInventoryRunner) Run(_ context.Context, _ string, args ...string) ([]byte, error) {
	if f.bad == args[1] {
		return nil, errors.New("unavailable")
	}
	switch args[1] {
	case "get-resources":
		return []byte(`{"ResourceTagMappingList":[]}`), nil
	case "get-caller-identity":
		return []byte("[\"123456789012\"]"), nil
	case "describe-instances":
		return []byte("{\"Reservations\":[]}"), nil
	case "describe-images":
		if slices.Contains(args, "Name=state,Values=available") {
			if f.bad == "swapped" {
				return []byte("[\"snap-other\"]"), nil
			}
			return []byte("[\"snap-a\"]"), nil
		}
		return []byte("[\"ami-a\"]"), nil
	case "describe-snapshots":
		return []byte("[\"snap-a\"]"), nil
	case "describe-auto-scaling-groups":
		if f.bad == "asg" {
			return []byte("[\"scaling\"]"), nil
		}
	}
	return []byte("[]"), nil
}

func TestCampaignIdleInventory(t *testing.T) {
	c := sharedWorkloadProject{scope: liveInventoryScope{ProjectID: "prj-test1234", Region: "us-east-1", Profile: "test"}, ready: map[string]campaignImage{"image": {identity: concurrentImageIdentity{AMI: "ami-a", SnapshotIDs: []string{"snap-a"}}}}}
	c.project.AccountID = "123456789012"
	for _, bad := range []string{"", "get-caller-identity", "describe-instances", "describe-images", "describe-snapshots", "describe-volumes", "describe-launch-templates", "get-resources", "asg", "swapped"} {
		c.runner = idleInventoryRunner{bad}
		if err := c.verifyIdleInventory(t.Context()); (bad == "") != (err == nil) {
			t.Fatalf("bad=%q: %v", bad, err)
		}
	}
	for _, pair := range [][2]string{{"abandon", ""}, {"cleanup", "after-builds"}, {"resume", "yes"}, {"", "always"}} {
		if campaignControls(pair[0], pair[1]) == nil {
			t.Fatal("unsafe controls accepted")
		}
	}
}
