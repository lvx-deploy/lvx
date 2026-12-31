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
				retain: "on-audit-failure",
				save: func(r campaignResult) error {
					if (mode == "write" && r.Pause != nil) || (mode == "capture" && len(r.Phases) > 0 && r.Phases[0].Status == "FAIL" && r.Teardown == "NOT RUN") {
						return errors.New("disk failure")
					}
					saved = r
					return nil
				},
			}
			if mode == "planned" {
				a.retain = "after-builds"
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
	prior, err := c.readPause(dir, specs, "resume")
	if err != nil {
		t.Fatal(err)
	}
	archived, err := os.ReadFile(filepath.Join(dir, prior.PreviousAttempt, "prior-campaign.json"))
	if err != nil || strings.Contains(string(archived), "private") || strings.Contains(string(archived), c.project.AccountID) {
		t.Fatal("missing or unsafe archived result")
	}
	reject := func() {
		t.Helper()
		if _, err := c.readPause(dir, specs, "resume"); err == nil {
			t.Fatal("unexpected continuation")
		}
	}
	point := *r.Pause
	point.Reason = saveImages
	pending := r
	pending.Pause, pending.Savepoint = nil, &point
	if err := pending.save(dir); err != nil {
		t.Fatal(err)
	}
	reject()
	if prior, err := c.readPause(dir, specs, "recover"); err != nil || prior.Pause == nil || prior.Pause.Reason != saveImages {
		t.Fatal("cannot recover saved image", err)
	}
	pending.Teardown = "IN PROGRESS"
	if err := pending.save(dir); err != nil {
		t.Fatal(err)
	}
	if _, err := c.readPause(dir, specs, "recover"); err == nil {
		t.Fatal("recovered after teardown started")
	}
	if err := r.save(dir); err != nil {
		t.Fatal(err)
	}
	if _, err := c.readPause(dir, specs, "recover"); err == nil {
		t.Fatal("unexpected recovery of an idle pause")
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

func TestCampaignSSODiagnostic(t *testing.T) {
	const text = "FAIL Credential Resolution      AWS SSO session expired or not logged in\nResult: NOT READY"
	for _, tc := range []struct {
		code   int
		output string
		want   bool
	}{
		{1, text, true}, {1, strings.Replace(text, "NOT READY", "FAILED", 1), true}, {0, text, false}, {-1, text, false}, {1, "SSO timeout", false},
		{1, "FAIL Credential Resolution  AccessDenied\nResult: NOT READY", false},
		{1, "AWS SSO session expired or not logged in", false},
	} {
		if campaignSSOFailure(&CmdResult{ExitCode: tc.code, Output: tc.output}) != tc.want {
			t.Fatalf("unexpected classification for %q", tc.output)
		}
	}
	for _, mode := range []string{"on-sso-expiry", "on-audit-or-sso"} {
		if campaignControls("", mode) != nil || campaignControls("resume", mode) != nil || campaignControls("cleanup", mode) == nil {
			t.Fatalf("unexpected controls for %q", mode)
		}
	}
}

func TestCampaignSSOContinuation(t *testing.T) {
	env := campaignEnv(t)
	specs, b, err := loadSharedRows(func(k string) string { return env[k] })
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		trigger, retain, reason string
		served                  int
	}{
		{"build", "on-sso-expiry", pauseBuildSSO, 0},
		{"before second", "on-audit-or-sso", pauseBeforeRowSSO, 1},
		{"reset", "on-sso-expiry", pauseResetSSO, 1},
		{"cleanup", "on-sso-expiry", pauseResetSSO, 1},
		{"before first", "on-sso-expiry", pauseBeforeRowSSO, 0},
		{"build", "on-audit-failure", "", 0},
		{"build", "", "", 0},
		{"audit", "on-sso-expiry", "", 0},
		{"audit", "on-audit-or-sso", "audit failed", 0},
		{"lost inventory", "on-sso-expiry", "", 0},
		{"active", "on-sso-expiry", "", 0},
		{"last reset", "on-sso-expiry", pauseResetSSO, 2},
		{"prior failure", "on-sso-expiry", "", 0},
		{"unrelated", "on-sso-expiry", "", 0},
	} {
		t.Run(tc.trigger+"/"+tc.retain, func(t *testing.T) {
			var saved campaignResult
			var invoked []string
			var setups, builds, deletes int
			resumed := false
			a := campaignActions{
				retain: tc.retain,
				setup:  func(context.Context) error { setups++; return nil },
				build: func(_ context.Context, rows []workloadMatrixSpec, measure measureBuildPhase) error {
					builds++
					return measure("build", []string{rows[0].Row.ID}, func() error {
						switch tc.trigger {
						case "build":
							return errBuildSSO
						case "audit":
							return errBuildAudit
						}
						return nil
					})
				},
				beforeService: func(context.Context) error {
					if resumed {
						return nil
					}
					switch tc.trigger {
					case "before first", "lost inventory":
						return errCampaignSSO
					case "before second", "prior failure":
						if len(invoked) == 1 {
							return errCampaignSSO
						}
					case "unrelated":
						return errors.New("access denied")
					}
					return nil
				},
				row: func(_ context.Context, s workloadMatrixSpec) (string, error) {
					invoked = append(invoked, s.Row.ID)
					if !resumed {
						switch tc.trigger {
						case "active":
							return "BLOCKED", errCampaignSSO
						case "prior failure":
							return "FAIL", nil
						case "reset", "cleanup":
							return "BLOCKED", errResetSSO
						case "last reset":
							if len(invoked) == 2 {
								return "BLOCKED", errResetSSO
							}
						}
					}
					return "PASS", nil
				},
				checkpoint: func(_ context.Context, reason string) (*campaignPause, error) {
					if tc.trigger == "lost inventory" {
						return nil, errors.New("inventory unavailable")
					}
					return &campaignPause{Reason: reason, Built: len(specs) - len(invoked)}, nil
				},
				teardown: func(context.Context) error { deletes++; return nil },
				save:     func(r campaignResult) error { r.Rows = slices.Clone(r.Rows); saved = r; return nil },
			}
			run := func() error { return executeCampaign(t.Context(), env[envCampaignCommit], specs, b, a) }
			err := run()
			if tc.reason == "" {
				if err == nil || errors.Is(err, errCampaignPaused) || saved.Pause != nil || deletes != 1 {
					t.Fatalf("unsafe pause or missing cleanup: %v", err)
				}
				return
			}
			if !errors.Is(err, errCampaignPaused) || deletes != 0 || saved.Pause == nil || saved.Pause.Reason != tc.reason || saved.Pause.Served != tc.served || len(invoked) != tc.served {
				t.Fatalf("unexpected checkpoint: %v %+v", err, saved.Pause)
			}
			prior := saved
			tampered := prior
			tampered.Rows = slices.Clone(prior.Rows)
			if tc.served == len(specs) {
				tampered.Rows[tc.served-1].Status = "PASS"
			} else {
				tampered.Rows[tc.served].Status = "PASS"
			}
			if validatePauseHistory(tampered, specs) == nil {
				t.Fatal("accepted changed row history")
			}
			resumed = true
			a.previous = &prior
			a.cleanupOnly = tc.trigger == "cleanup"
			a.retain = ""
			if err := run(); err != nil {
				t.Fatal(err)
			}
			if setups != 1 || builds != 1 || deletes != 1 || saved.Pause != nil || saved.Teardown != "PASS" {
				t.Fatal("repeated setup, builds, or cleanup")
			}
			if a.cleanupOnly {
				if len(invoked) != 1 || saved.Rows[0].Status != "BLOCKED" {
					t.Fatal("cleanup ran a service or changed the interrupted result")
				}
			} else if !slices.Equal(invoked, []string{"general-g5", "general-g6"}) || saved.Rows[0].Status != "PASS" || saved.Rows[1].Status != "PASS" {
				t.Fatalf("incorrect continuation: %v", invoked)
			}
			if tc.reason == pauseResetSSO && prior.Rows[tc.served-1].Status != "BLOCKED" {
				t.Fatal("lost interrupted reset evidence")
			}
		})
	}
}

func TestCampaignSSOResetRequiresSuccessfulChecks(t *testing.T) {
	for _, fail := range []bool{true, false} {
		check := workloadStep{Name: "reasoning API", Run: func(context.Context) error {
			if fail {
				return errors.New("failed assertion")
			}
			return nil
		}}
		cleanup := workloadStep{Name: "row cleanup and shared project verification", Run: func(context.Context) error { return errResetSSO }}
		steps, err := executeWorkloadSteps(t.Context(), nil, []workloadStep{check}, cleanup, time.Minute)
		status, err := campaignRowOutcome(steps, err)
		if status != "BLOCKED" || (err == errResetSSO) == fail {
			t.Fatalf("fail=%v, %v, %v", fail, steps, err)
		}
	}
}

// A locally settled image can survive a failed read. Neither a diagnostic
// checkpoint nor an active serving step is evidence of a safe idle project.
func TestCampaignSavepoints(t *testing.T) {
	env := campaignEnv(t)
	specs, b, err := loadSharedRows(func(k string) string { return env[k] })
	if err != nil {
		t.Fatal(err)
	}
	for _, mode := range []string{"normal", "expiry", "no approval", "drift", "denied", "mutation", "write", "before service", "live service", "verified", "cleanup"} {
		t.Run(mode, func(t *testing.T) {
			var saved campaignResult
			var setup, builds, rows, deleted int
			var events []string
			built := 0
			a := campaignActions{
				retain: "on-audit-or-sso", deferVerification: mode != "no approval",
				setup: func(context.Context) error { setup++; return nil },
				snapshot: func(reason string) (*campaignPause, error) {
					binding := "same files"
					if mode == "drift" && saved.Builds == "IN PROGRESS" && saved.Savepoint != nil && saved.Savepoint.Reason == saveImages {
						binding = "changed files"
					}
					return &campaignPause{Reason: reason, Built: built - rows, Binding: binding}, nil
				},
				checkpoint: func(context.Context, string) (*campaignPause, error) {
					t.Fatal("unverified hold called verified pause")
					return nil, nil
				},
				build: func(_ context.Context, batch []workloadMatrixSpec, measure measureBuildPhase) error {
					builds++
					if saved.Savepoint == nil || saved.Savepoint.Reason != saveNetwork {
						t.Fatal("network was not saved")
					}
					if err := measure(phaseStage, nil, func() error {
						if saved.Savepoint != nil {
							t.Fatal("staging retained stale point")
						}
						return nil
					}); err != nil {
						return err
					}
					if saved.Savepoint == nil || saved.Savepoint.Reason != saveStage {
						t.Fatal("staged checkpoint lost")
					}
					if err := measure(phaseImages, nil, func() error {
						if saved.Savepoint != nil {
							t.Fatal("image mutation retained stale point")
						}
						if mode == "mutation" {
							return errReadExpired
						}
						built = len(batch)
						return nil
					}); err != nil {
						return err
					}
					if saved.Savepoint == nil || saved.Savepoint.Reason != saveImages {
						t.Fatal("no local READY point")
					}
					return measure(phaseVerify, nil, func() error {
						switch mode {
						case "normal", "live service", "before service", "verified":
							return nil
						case "denied":
							return errors.New("access denied")
						default:
							return errReadExpired
						}
					})
				},
				beforeService: func(context.Context) error {
					if mode == "before service" {
						return errReadExpired
					}
					if mode == "verified" && rows == 1 {
						return errReadExpired
					}
					return nil
				},
				row: func(_ context.Context, s workloadMatrixSpec) (string, error) {
					if saved.Savepoint != nil || specs[rows].Row.ID != s.Row.ID {
						t.Fatal("unsafe service continuation")
					}
					rows++
					if mode == "live service" {
						return "BLOCKED", errReadExpired
					}
					return "PASS", nil
				},
				teardown: func(context.Context) error {
					deleted++
					if saved.Savepoint != nil {
						t.Fatal("stale checkpoint at teardown")
					}
					return nil
				},
				save: func(r campaignResult) error {
					if r.Savepoint != nil && r.Savepoint.Reason == saveImages && mode == "write" {
						return errors.New("cannot save")
					}
					if r.Savepoint != nil {
						events = append(events, r.Savepoint.Reason)
					}
					r.Rows = slices.Clone(r.Rows)
					saved = r
					return nil
				},
			}
			run := func() error { return executeCampaign(t.Context(), env[envCampaignCommit], specs, b, a) }
			err := run()
			switch mode {
			case "normal":
				if err != nil || deleted != 1 || rows != 2 || saved.Savepoint != nil || !slices.Contains(events, saveVerified) || !slices.Contains(events, saveReset) {
					t.Fatalf("missing progress %v: %v", events, err)
				}
			case "expiry", "cleanup", "before service", "verified":
				if !errors.Is(err, errVerificationPending) || saved.Pause != nil || saved.Savepoint == nil || saved.Teardown != "NOT RUN" || deleted != 0 || saved.Savepoint.Served != rows {
					t.Fatalf("verification failure lost progress %v %+v", err, saved)
				}
				// Simulate the separately tested read-only handoff.
				prior := saved
				prior.Pause, prior.Savepoint = prior.Savepoint, nil
				a.previous = &prior
				a.retain = ""
				a.deferVerification = false
				a.cleanupOnly = mode == "cleanup"
				if err := run(); err != nil || deleted != 1 || setup != 1 || builds != 1 || saved.Savepoint != nil || saved.Teardown != "PASS" || (!a.cleanupOnly && rows != 2) || (a.cleanupOnly && rows != 0) {
					t.Fatalf("unexpected replay: %v %+v", err, saved)
				}
			default:
				if err == nil || errors.Is(err, errVerificationPending) || saved.Savepoint != nil || saved.Pause != nil || deleted != 1 || saved.Teardown != "PASS" {
					t.Fatalf("unsafe retention: %v %+v", err, saved)
				}
			}
		})
	}
}

func TestCampaignExpiredReadCategories(t *testing.T) {
	for _, tc := range []struct {
		category string
		want     bool
	}{
		{"expired AWS credentials", true}, {"expired AWS SSO session", true}, {"AWS credential retrieval failed", false}, {"AWS access denied", false}, {"AWS request timed out", false}, {"expired AWS credentials) extra", false},
	} {
		if expiredAWSRead(errors.New("aws exited with code 1 ("+tc.category+")")) != tc.want {
			t.Errorf("expiry classification %q", tc.category)
		}
	}
}
