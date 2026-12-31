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
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"testing/synctest"
	"time"
)

func ohioBudget() workloadBudget {
	start := time.Now().UTC().Truncate(time.Second)
	return workloadBudget{Started: start, WorkDeadline: start.Add(7 * time.Hour), CeilingCents: 5000, HourlyEnvelopeCents: 350, FixedEnvelopeCents: 1500, CleanupReserveCents: 1000}
}

func TestWorkWindowApprovalMatchesLaunch(t *testing.T) {
	env := campaignEnv(t)
	b := ohioBudget()
	env[EnvE2EAWSWorkloadStarted] = b.Started.Format(time.RFC3339)
	env[EnvE2EAWSWorkloadApprovedMinutes] = "420"
	env[EnvE2EAWSWorkloadHourly] = "350"
	env[EnvE2EAWSWorkloadFixed] = "1500"
	for _, minutes := range []int{230, 420, 421} {
		env[EnvE2EAWSWorkloadDeadline] = b.Started.Add(time.Duration(minutes) * time.Minute).Format(time.RFC3339)
		_, _, err := loadSharedRows(func(k string) string { return env[k] })
		if (minutes == 420) != (err == nil) {
			t.Errorf("configured %d: %v", minutes, err)
		}
	}
	env[EnvE2EAWSWorkloadDeadline] = b.WorkDeadline.Format(time.RFC3339)
	delete(env, EnvE2EAWSWorkloadApprovedMinutes)
	if _, _, err := loadSharedRows(func(k string) string { return env[k] }); err == nil {
		t.Fatal("missing approval accepted")
	}
	limit, err := windowLimit(b, 2*time.Hour, time.Time{})
	if err != nil || limit.Sub(b.WorkDeadline) != 514*time.Second {
		t.Fatalf("wrong spend limit: %v %v", limit, err)
	}
	if _, err = windowLimit(b, 2*time.Hour, b.WorkDeadline.Add(119*time.Minute)); err == nil {
		t.Fatal("lost cleanup reserve")
	}
	limited, err := windowLimit(b, 2*time.Hour, b.WorkDeadline.Add(121*time.Minute))
	if err != nil || limited.Sub(b.WorkDeadline) != time.Minute {
		t.Fatal("did not reserve time for cleanup")
	}
	b.CeilingCents = 100000
	if limit, err = windowLimit(b, 2*time.Hour, time.Time{}); err != nil || limit.Sub(b.Started) != 24*time.Hour {
		t.Fatal("24-hour guard lost")
	}
}

func TestWorkWindowLiveOperator(t *testing.T) {
	dir := t.TempDir()
	if err := os.Chmod(dir, 0700); err != nil {
		t.Fatal(err)
	}
	b := ohioBudget()
	w, closeWindow, err := openWorkWindow(t.Context(), dir, b, 2*time.Hour, time.Time{}, false, t.Logf)
	if err != nil {
		t.Fatal(err)
	}
	defer closeWindow()
	b.window = w
	w.mu.Lock()
	id := w.record.RunID
	w.mu.Unlock()
	until := b.WorkDeadline.Add(5 * time.Minute)
	run := func(want bool, args ...string) string {
		t.Helper()
		cmd := exec.Command("python3", append([]string{"-B", "../../qualification/scripts/qualification_window.py"}, args...)...)
		out, err := cmd.CombinedOutput()
		if (err == nil) != want {
			t.Fatalf("command result %v: %s", err, out)
		}
		return string(out)
	}
	if out := run(true, "status", dir); !strings.Contains(out, id) {
		t.Fatal("missing invocation ID")
	}
	args := []string{"extend", dir, "--until", until.Format(time.RFC3339)}
	run(true, args...)
	run(false, append(args, "--approve", "--run-id", "other")...)
	run(false, append(args, "--approve")...)
	if b.current().WorkDeadline != b.WorkDeadline {
		t.Fatal("preview changed the budget")
	}
	run(true, append(args, "--approve", "--run-id", id)...)
	if !b.current().WorkDeadline.Equal(until) {
		t.Fatal("operator approval not applied")
	}
	run(false, append(args, "--approve", "--run-id", id)...)
	if err := b.sealWindow(); err != nil {
		t.Fatal(err)
	}
	run(false, "extend", dir, "--until", until.Add(time.Minute).Format(time.RFC3339), "--approve", "--run-id", id)
	var record windowRecord
	data, err := os.ReadFile(w.path)
	if err != nil || json.Unmarshal(data, &record) != nil || record.Active || len(record.Changes) != 1 || record.Changes[0].EstimateCents != 4980 || !record.Deadline.Equal(until) {
		t.Fatal("incorrect approval history")
	}
}

func TestWorkWindowRunningCampaign(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		env := campaignEnv(t)
		specs, b, err := loadSharedRows(func(k string) string { return env[k] })
		if err != nil {
			t.Fatal(err)
		}
		b.WorkDeadline = b.Started.Add(2 * time.Minute)
		for i := range specs {
			specs[i].Deadline = 2*time.Minute + specs[i].CleanupTimeout
		}
		limit := b.Started.Add(15 * time.Minute)
		ctx, cancel := context.WithDeadline(t.Context(), limit)
		defer cancel()
		w := &workWindow{ctx: ctx, cancel: cancel, path: filepath.Join(t.TempDir(), "work-window.json"),
			record: windowRecord{RunID: "run", Initial: b, Deadline: b.WorkDeadline, Latest: limit, Active: true}}
		w.arm()
		defer func() { w.timer.Stop() }()
		b.window = w
		next := b.WorkDeadline.Add(3 * time.Minute)
		request := windowRequest{Action: "extend", RunID: "run", Previous: b.WorkDeadline, Until: next, Approve: true}
		var rows, cleanup int
		actions := campaignActions{
			setup: func(context.Context) error { return nil },
			build: func(context.Context, []workloadMatrixSpec, measureBuildPhase) error { return nil },
			save:  func(campaignResult) error { return nil },
			row: func(rowCtx context.Context, s workloadMatrixSpec) (string, error) {
				rows++
				step := workloadStep{Name: "regional workload measurement", Run: func(stepCtx context.Context) error {
					if rows == 1 {
						for _, change := range []func(*windowRequest){
							func(r *windowRequest) { r.RunID = "wrong" }, func(r *windowRequest) { r.Approve = false },
							func(r *windowRequest) { r.Until = r.Previous }, func(r *windowRequest) { r.Until = limit.Add(time.Second) },
							func(r *windowRequest) { r.Previous = r.Previous.Add(-time.Second) },
						} {
							bad := request
							change(&bad)
							if w.request(bad) == nil {
								t.Fatal("invalid extension accepted")
							}
						}
						if err := w.request(request); err != nil {
							t.Fatal(err)
						}
						if w.request(request) == nil {
							t.Fatal("stale extension accepted")
						}
						time.Sleep(2 * time.Minute)
						if stepCtx.Err() != nil || time.Now().Before(b.WorkDeadline) || b.check(time.Now()) != nil {
							t.Fatal("active measurement stopped at old deadline")
						}
					} else {
						<-stepCtx.Done()
						if !time.Now().Equal(next) {
							t.Fatalf("wrong expiry %v", time.Now())
						}
						return stepCtx.Err()
					}
					return nil
				}}
				_, err := executeBoundedWorkload(rowCtx, s, b, nil, []workloadStep{step}, workloadStep{Name: "reset", Run: func(context.Context) error { return nil }})
				if err != nil {
					return "BLOCKED", err
				}
				return "PASS", nil
			},
			teardown: func(c context.Context) error {
				cleanup++
				if end, ok := c.Deadline(); !ok || !end.Equal(next.Add(specs[0].CleanupTimeout)) || c.Err() != nil {
					t.Fatal("cleanup lost its independent window")
				}
				if w.request(windowRequest{RunID: "run", Previous: next, Until: limit, Approve: true, Action: "extend"}) == nil {
					t.Fatal("extended during cleanup")
				}
				return nil
			},
		}
		if executeCampaign(ctx, env[envCampaignCommit], specs, b, actions) == nil || rows != 2 || cleanup != 1 {
			t.Fatalf("rows=%d cleanup=%d", rows, cleanup)
		}
	})
}

func TestWorkWindowRejectsLateOrUnrecordedApprovals(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		b := ohioBudget()
		ctx, cancel := context.WithDeadline(t.Context(), b.WorkDeadline.Add(time.Hour))
		defer cancel()
		w := &workWindow{ctx: ctx, cancel: cancel, record: windowRecord{RunID: "run", Initial: b, Deadline: b.WorkDeadline, Latest: b.WorkDeadline.Add(time.Hour), Active: true}}
		w.arm()
		req := windowRequest{RunID: "run", Previous: b.WorkDeadline, Until: b.WorkDeadline.Add(time.Minute), Approve: true, Action: "extend"}
		if w.request(req) == nil {
			t.Fatal("extended without a writable approval record")
		}
		w.path = filepath.Join(t.TempDir(), "work-window.json")
		req.Until = b.WorkDeadline.Add(10 * time.Minute)
		if w.request(req) == nil {
			t.Fatal("accepted over-budget extension")
		}
		req.Until = b.WorkDeadline.Add(time.Minute)
		time.Sleep(7 * time.Hour)
		synctest.Wait()
		if ctx.Err() == nil || w.request(req) == nil || !w.record.Deadline.Equal(b.WorkDeadline) {
			t.Fatal("expired work was revived")
		}
	})
}

func TestWorkWindowCompletionBudget(t *testing.T) {
	env := campaignEnv(t)
	get := func(k string) string { return env[k] }
	delete(env, EnvE2EAWSWorkloadDeadline)
	if _, _, err := loadSharedRows(get); err == nil {
		t.Fatal("approved duration without a matching deadline was ignored")
	}
	delete(env, EnvE2EAWSWorkloadApprovedMinutes)
	env[EnvE2EAWSWorkloadHourly], env[EnvE2EAWSWorkloadFixed] = "350", "1500"
	specs, b, err := loadSharedRows(get)
	if err != nil || !b.Completion || b.WorkDeadline.Sub(b.Started) != 25704*time.Second {
		t.Fatalf("expected 7h8m24s to the reserve: %+v, %v", b, err)
	}
	if b.check(b.WorkDeadline.Add(-time.Second)) != nil || b.check(b.WorkDeadline) == nil {
		t.Fatal("incorrect reserve boundary")
	}
	if _, err := windowLimit(b, specs[0].CleanupTimeout, b.WorkDeadline.Add(time.Minute)); err == nil {
		t.Fatal("allowed outer timeout to truncate completion mode")
	}
	env[EnvE2EAWSWorkloadCeiling] = "200"
	if _, long, err := loadSharedRows(get); err != nil || long.WorkDeadline.Sub(long.Started) <= 24*time.Hour {
		t.Fatal("unrequested wall clock limit")
	}
	for _, v := range []string{"", "none", "25", "10001"} {
		env[EnvE2EAWSWorkloadCeiling] = v
		if _, _, err := loadSharedRows(get); err == nil {
			t.Fatalf("unsafe budget %q accepted", v)
		}
	}
}

func TestWorkWindowOperatorControls(t *testing.T) {
	for _, mode := range []string{"abort-build", "abort-row", "abort-pending", "abort-verifying", "abort-failed-cleanup", "batch", "before-service", "after-service", "unsafe", "last-row", "failed-row"} {
		t.Run(mode, func(t *testing.T) {
			env := campaignEnv(t)
			delete(env, EnvE2EAWSWorkloadDeadline)
			delete(env, EnvE2EAWSWorkloadApprovedMinutes)
			specs, b, err := loadSharedRows(func(k string) string { return env[k] })
			if err != nil {
				t.Fatal(err)
			}
			dir := t.TempDir()
			if err := os.Chmod(dir, 0700); err != nil {
				t.Fatal(err)
			}
			w, closeWindow, err := openWorkWindow(t.Context(), dir, b, time.Hour, time.Time{}, true, t.Logf)
			if err != nil {
				t.Fatal(err)
			}
			defer closeWindow()
			b.window = w
			w.mu.Lock()
			id := w.record.RunID
			w.mu.Unlock()
			command := func(ok bool, action string, args ...string) {
				t.Helper()
				cmd := exec.Command("python3", append([]string{"-B", "../../qualification/scripts/qualification_window.py", action, dir, "--run-id", id}, args...)...)
				if out, err := cmd.CombinedOutput(); ok != (err == nil) {
					t.Fatalf("%s %v: %s", action, err, out)
				}
			}
			request := func(action string) {
				t.Helper()
				if action == "abort" {
					command(true, action)
					if w.ctx.Err() == nil {
						t.Fatal("abort did not cancel work")
					}
				} else {
					command(true, action, "--approve-idle-charges")
					if w.ctx.Err() != nil {
						t.Fatal("pause interrupted active work")
					}
				}
			}
			var rows, cleanups int
			var saved campaignResult
			a := campaignActions{
				setup: func(context.Context) error { return nil },
				build: func(ctx context.Context, batch []workloadMatrixSpec, _ measureBuildPhase) error {

					switch mode {
					case "abort-build":
						command(false, "pause")
						command(false, "abort", "--run-id", strings.Repeat("0", 32))
						request("abort")
						return ctx.Err()
					case "batch":
						request("pause")
						return errBatchDrained
					case "before-service", "unsafe", "abort-verifying", "abort-pending":
						request("pause")
						if mode == "abort-pending" {
							request("abort")
						}
					}
					return nil
				},
				row: func(ctx context.Context, spec workloadMatrixSpec) (string, error) {
					rows++
					switch mode {
					case "abort-row", "abort-failed-cleanup":
						request("abort")
						return "BLOCKED", ctx.Err()
					case "after-service", "failed-row":
						request("pause")
						if mode == "failed-row" {
							return "FAIL", nil
						}
					case "last-row":
						if rows == 2 {
							command(false, "pause", "--approve-idle-charges")
						}
					}
					return "PASS", nil
				},
				checkpoint: func(ctx context.Context, reason string) (*campaignPause, error) {
					if mode == "unsafe" {
						return nil, errors.New("active worker")
					}
					if mode == "abort-verifying" {
						request("abort")
					}
					built := len(specs) - rows
					if mode == "batch" {
						built = 1
					}
					return &campaignPause{Reason: reason, Built: built, At: time.Now()}, nil
				},
				save: func(r campaignResult) error { saved = r; return nil },
				teardown: func(ctx context.Context) error {
					cleanups++
					if ctx.Err() != nil {
						t.Fatal("aborted cleanup context")
					}
					if mode == "abort-failed-cleanup" {
						return errors.New("inventory failed")
					}
					return nil
				},
			}
			err = executeCampaign(w.ctx, env[envCampaignCommit], specs, b, a)
			switch mode {
			case "batch", "before-service", "after-service":
				if !errors.Is(err, errCampaignPaused) || saved.Pause == nil || saved.Pause.Reason != pauseOperator || cleanups != 0 || saved.Teardown != "NOT RUN" {
					t.Fatalf("pause %+v %v", saved, err)
				}
				if (mode == "after-service") != (saved.Pause.Served == 1) {
					t.Fatal("wrong row checkpoint")
				}
				a.previous = &saved
				a.build = func(_ context.Context, batch []workloadMatrixSpec, _ measureBuildPhase) error {
					if mode != "batch" || len(batch) != 1 || batch[0].Row.ID != specs[1].Row.ID {
						t.Fatal("repeated completed build")
					}
					return nil
				}
				a.row = func(_ context.Context, s workloadMatrixSpec) (string, error) {
					if s.Row.ID != specs[rows].Row.ID {
						t.Fatal("repeated completed service")
					}
					rows++
					return "PASS", nil
				}
				b.window = nil
				if err := executeCampaign(t.Context(), env[envCampaignCommit], specs, b, a); err != nil || cleanups != 1 || rows != 2 || saved.Teardown != "PASS" {
					t.Fatalf("resume %+v %v", saved, err)
				}
			default:
				if cleanups != 1 || saved.Pause != nil || (err == nil) != (mode == "last-row") || (saved.Teardown == "FAIL") != (mode == "abort-failed-cleanup") {
					t.Fatalf("result %+v %v", saved, err)
				}
				if strings.HasPrefix(mode, "abort") && (!errors.Is(err, errOperatorAbort) || rows > 1) {
					t.Fatalf("abort %v, rows %d", err, rows)
				}
			}
		})
	}
}

func TestWorkWindowOptionalLimits(t *testing.T) {
	env := campaignEnv(t)
	get := func(key string) string { return env[key] }
	env[EnvE2EAWSWorkloadUncapped] = "1"
	if _, _, err := loadSharedRows(get); err == nil {
		t.Fatal("conflicting spending approvals")
	}
	delete(env, EnvE2EAWSWorkloadCeiling)
	_, timed, err := loadSharedRows(get)
	if err != nil || timed.Completion || timed.check(timed.WorkDeadline) == nil {
		t.Fatal("time-only limit lost", err)
	}
	delete(env, EnvE2EAWSWorkloadDeadline)
	delete(env, EnvE2EAWSWorkloadApprovedMinutes)
	specs, b, err := loadSharedRows(get)
	if err != nil || !b.Completion || !b.WorkDeadline.IsZero() || specs[0].Deadline != 0 || b.check(time.Now().Add(72*time.Hour)) != nil {
		t.Fatal("unexpected total cutoff", err)
	}
	if _, err := windowLimit(b, time.Hour, time.Now().Add(36*time.Hour)); err == nil {
		t.Fatal("accepted outer cutoff")
	}
	dir := t.TempDir()
	if err := os.Chmod(dir, 0700); err != nil {
		t.Fatal(err)
	}
	w, close, err := openWorkWindow(t.Context(), dir, b, time.Hour, time.Time{}, true, t.Logf)
	if err != nil {
		t.Fatal(err)
	}
	defer close()
	b.window = w
	child, stop := b.workContext(t.Context())
	defer stop()
	if child.Err() != nil {
		t.Fatal("unexpected cancellation")
	}
	w.mu.Lock()
	id := w.record.RunID
	w.mu.Unlock()
	for _, action := range []string{"status", "pause", "abort"} {
		args := []string{"-B", "../../qualification/scripts/qualification_window.py", action, dir}
		if action != "status" {
			args = append(args, "--run-id", id)
		}
		if action == "pause" {
			args = append(args, "--approve-idle-charges")
		}
		out, err := exec.Command("python3", args...).CombinedOutput()
		if err != nil || !strings.Contains(string(out), "No work deadline.") {
			t.Fatalf("%s: %s %v", action, out, err)
		}
	}
	select {
	case <-child.Done():
	case <-time.After(time.Second):
		t.Fatal("abort failed")
	}
}

func TestWorkWindowRaise(t *testing.T) {
	for _, completion := range []bool{false, true} {
		b := ohioBudget()
		b.Completion = completion
		if completion {
			b.WorkDeadline, _ = b.spendingLimit()
		}
		dir := t.TempDir()
		if err := os.Chmod(dir, 0700); err != nil {
			t.Fatal(err)
		}
		w, close, err := openWorkWindow(t.Context(), dir, b, time.Hour, time.Time{}, true, t.Logf)
		if err != nil {
			t.Fatal(err)
		}
		defer close()
		b.window = w
		w.mu.Lock()
		id := w.record.RunID
		w.mu.Unlock()
		for _, approve := range []bool{false, true} {
			args := []string{"-B", "../../qualification/scripts/qualification_window.py", "raise", dir, "--usd", "80"}
			if approve {
				args = append(args, "--run-id", id, "--approve")
			}
			if out, err := exec.Command("python3", args...).CombinedOutput(); err != nil {
				t.Fatalf("%s %v", out, err)
			}
			live := b.current()
			if (live.CeilingCents == 8000) != approve || live.WorkDeadline.After(b.WorkDeadline) != (completion && approve) || live.validate() != nil {
				t.Fatalf("incorrect raised budget %+v", live)
			}
		}
		if w.request(windowRequest{Action: "raise", RunID: id, Approve: true, Previous: b.current().WorkDeadline, PreviousCents: 5000, CeilingCents: 9000}) == nil {
			t.Fatal("accepted stale approval")
		}
	}
}
