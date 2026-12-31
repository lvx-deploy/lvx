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
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"lvx-deploy/internal/defaults"
	"lvx-deploy/internal/types/common"
	"lvx-deploy/internal/types/plan"
	"lvx-deploy/internal/types/state"
)

func activeFixture(t *testing.T) ([]workloadMatrixSpec, workloadBudget, *sharedWorkloadProject) {
	t.Helper()
	env := campaignEnv(t)
	specs, b, err := loadSharedRows(func(k string) string { return env[k] })
	if err != nil {
		t.Fatal(err)
	}
	dir, project := t.TempDir(), t.TempDir()
	for _, name := range []string{defaults.PlanFileName, defaults.StateFileName} {
		if err := os.WriteFile(filepath.Join(project, name), []byte("unchanged"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	c := &sharedWorkloadProject{campaignDir: dir, dir: dir, budget: b, concurrency: 2, baseline: campaignBaseline{nat: "original"}, ready: map[string]campaignImage{"first": {}, "second": {}}, workloadRun: workloadRun{project: liveAWSProject{Dir: project}, commit: []byte(env[envCampaignCommit]), cliHash: "cli", sidecarHash: "sidecar"}}
	return specs, b, c
}

func passedSteps(row workloadMatrixRow, n int) []workloadResult {
	var passed []workloadResult
	for _, name := range append([]string{"service and resume"}, compatibilityNames(row)...)[:n] {
		passed = append(passed, workloadResult{Name: name, ID: workloadStepID(name), Status: "PASS", ElapsedMS: 25})
	}
	return passed
}

func TestCampaignActiveHandoff(t *testing.T) {
	for _, mode := range []string{"approved", "default", "abort", "drift", "assertion", "write", "cleanup"} {
		t.Run(mode, func(t *testing.T) {
			specs, b, c := activeFixture(t)
			var disk campaignResult
			var teardowns int
			c.holdActive = mode != "default"
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			a := campaignActions{owner: c, retain: "on-sso-expiry", checkpoint: func(context.Context, string) (*campaignPause, error) {
				t.Fatal("active hold cannot be idle")
				return nil, nil
			}, beforeService: func(context.Context) error { return nil },
				setup: func(context.Context) error { return nil }, build: func(context.Context, []workloadMatrixSpec, measureBuildPhase) error { return nil },
				row: func(ctx context.Context, s workloadMatrixSpec) (string, error) {
					point := &campaignActive{Row: s.Row.ID, Started: time.Now(), ServiceHash: strings.Repeat("a", 64), Passed: passedSteps(s.Row, 6)}
					if err := c.saveActive(saveService, point); err != nil {
						return "BLOCKED", err
					}
					switch mode {
					case "abort":
						cancel()
					case "drift":
						if err := os.WriteFile(filepath.Join(c.project.Dir, defaults.StateFileName), []byte("changed"), 0600); err != nil {
							t.Fatal(err)
						}
					case "assertion":
						return "FAIL", errors.New("failed assertion")
					}
					return "IN PROGRESS", errActiveExpired
				},
				teardown: func(context.Context) error { teardowns++; return nil },
				save: func(r campaignResult) error {
					r.BuildConcurrency, r.CLIHash, r.SidecarHash = c.concurrency, c.cliHash, c.sidecarHash
					if mode == "write" && r.Savepoint != nil {
						return errors.New("disk full")
					}
					disk = r
					return r.save(c.campaignDir)
				}}
			err := executeCampaign(ctx, string(c.commit), specs, b, a)
			if mode != "approved" && mode != "cleanup" {
				if err == nil || errors.Is(err, errActiveHeld) || teardowns != 1 || disk.Savepoint != nil {
					t.Fatal("unsafe hold", err, teardowns)
				}
				return
			}
			if !errors.Is(err, errActiveHeld) || teardowns != 0 || disk.Savepoint == nil || disk.Pause != nil {
				t.Fatal("missing active hold", err)
			}
			c.budget.Started = time.Now().Add(time.Second)
			if _, err := c.readPause(c.campaignDir, specs, "resume"); err == nil {
				t.Fatal("active checkpoint allowed idle resume")
			}
			action := "recover"
			if mode == "cleanup" {
				action = "cleanup"
			}
			prior, err := c.readPause(c.campaignDir, specs, action)
			if err != nil {
				t.Fatal(err)
			}
			if len(prior.Pause.Active.Passed) != 6 {
				t.Fatal("prior results lost")
			}
			a.previous = &prior
			a.cleanupOnly = mode == "cleanup"
			a.setup = func(context.Context) error { t.Fatal("repeated setup"); return nil }
			a.build = func(context.Context, []workloadMatrixSpec, measureBuildPhase) error {
				t.Fatal("repeated builds")
				return nil
			}
			rows := 0
			a.row = func(context.Context, workloadMatrixSpec) (string, error) { rows++; return "PASS", nil }
			if err := executeCampaign(t.Context(), string(c.commit), specs, b, a); err != nil || teardowns != 1 || disk.Savepoint != nil || rows != map[bool]int{true: 0, false: 2}[a.cleanupOnly] {
				t.Fatal(err, teardowns, rows)
			}
		})
	}
}

func TestCampaignWatchBinding(t *testing.T) {
	var p plan.Project
	var s state.Project
	s.Images = []state.Image{{}}
	s.Images[0].ID = "img-one"
	s.Images[0].Build.TaskID = "original"
	a := &campaignActive{Build: []concurrentImageIdentity{{ImageID: "img-one"}}}
	hash := func() string {
		digest, err := watchBinding(liveAWSProject{}, "workspace", p, s, a)
		if err != nil {
			t.Fatal(err)
		}
		return digest
	}
	before := hash()
	now := time.Now()
	s.Images[0].Build.UpdatedAt = &now
	s.Images[0].Build.Phase = "WARMING"
	if before != hash() || s.Images[0].Build.UpdatedAt == nil {
		t.Fatal("journal progress changed identity or was mutated")
	}
	s.Images[0].Build.TaskID = "another"
	if before == hash() {
		t.Fatal("accepted a different task")
	}
	s.Images[0].Build.TaskID = "original"
	p.OnDeploy = common.ActionDelete
	if before == hash() || verifyWatchSession(p, s, a) == nil {
		t.Fatal("accepted deletion intent")
	}
	p.OnDeploy = ""
	a.ResumeChecked = true
	if before == hash() {
		t.Fatal("accepted changed resume history")
	}
}

func TestCampaignActiveHistory(t *testing.T) {
	specs, _, _ := activeFixture(t)
	now := time.Now()
	a := &campaignActive{Row: specs[0].Row.ID, Started: now, Build: []concurrentImageIdentity{{ImageID: "img-one", TaskID: "task", WorkerInstance: "i-01234567", LogGroup: "group", LogStream: "stream"}}}
	cp := &campaignPause{Reason: saveBuildWatch, Active: a, At: now}
	r := campaignResult{Pause: cp, Builds: "IN PROGRESS", BuildConcurrency: 1}
	for _, s := range specs {
		r.Rows = append(r.Rows, workloadResult{ID: s.Row.ID, Status: "NOT RUN"})
	}
	if err := validatePauseHistory(r, specs); err != nil {
		t.Fatal(err)
	}
	a.Build[0].TaskID = ""
	if validatePauseHistory(r, specs) == nil {
		t.Fatal("accepted missing worker task")
	}
	a.Build = nil
	a.ServiceHash = strings.Repeat("b", 64)
	a.Watch = true
	cp.Reason = saveServiceWatch
	cp.Built = len(specs)
	r.Builds = "PASS"
	r.Rows[0].Status = "IN PROGRESS"
	if err := validatePauseHistory(r, specs); err != nil {
		t.Fatal(err)
	}
	a.Passed = passedSteps(specs[0].Row, 4)
	if validatePauseHistory(r, specs) == nil {
		t.Fatal("unsettled service has passes")
	}
	a.Watch = false
	cp.Reason = saveService
	if err := validatePauseHistory(r, specs); err != nil || len(resumePrefix(a.Passed)) != 1 {
		t.Fatal("privacy group must be replayed", err)
	}
	a.Passed = passedSteps(specs[0].Row, 6)
	if len(resumePrefix(a.Passed)) != 6 {
		t.Fatal("lost complete privacy evidence")
	}
	a.Passed[3].Status = "FAIL"
	if validatePauseHistory(r, specs) == nil {
		t.Fatal("failed check became a pass")
	}
	a.Passed = passedSteps(specs[0].Row, 6)
	a.Passed[1], a.Passed[2] = a.Passed[2], a.Passed[1]
	if validatePauseHistory(r, specs) == nil {
		t.Fatal("reordered checks accepted")
	}
}

func benchmarkSample(t *testing.T, spec workloadMatrixSpec, i int) json.RawMessage {
	pair := benchmarkCases[i]
	cell := map[string]any{"target_input_tokens": pair[0], "max_output_tokens": 256, "concurrency": pair[1], "requests": 30, "successes": 30, "failures": map[string]int{}, "measurement_seconds": 1, "prompt_tokens": map[string]int{"min": pair[0], "max": pair[0]}, "completion_tokens": map[string]int{"min": 1, "max": 2}, "ttft_ms": map[string]int{"p50": 1, "p95": 2}, "latency_ms": map[string]int{"p50": 2, "p95": 3}}
	data, err := json.Marshal(map[string]any{"generator": map[string]string{"region": "us-east-2", "instance_type": "c6i.large"}, "tokenizer_repo": spec.Row.Model, "tokenizer_revision": spec.Revision, "tokenizer_backend": spec.Row.TokenizerBackend, "transformers_version": spec.Campaign.Transformers, "warmup_per_cell": 5, "samples_per_cell": 30, "cells": []any{cell}})
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func TestCampaignBenchmarkReattach(t *testing.T) {
	specs, _, c := activeFixture(t)
	spec := specs[0]
	b := benchmarkProgress{Run: strings.Repeat("1", 32), Instance: "i-0123456789abcdef0", Command: "01234567-89ab-cdef-0123-456789abcdef"}
	for i := 0; i < 4; i++ {
		b.Cells = append(b.Cells, benchmarkSample(t, spec, i))
	}
	c.active = &campaignActive{Benchmark: &b}
	writes := 0
	c.publish = func(cp *campaignPause) error { writes++; return nil }
	calls := 0
	runner := livePreflightProcessFunc(func(_ context.Context, name string, args ...string) ([]byte, error) {
		calls++
		if name != "aws" || !slices.Contains(args, "get-command-invocation") || !slices.Contains(args, b.Command) || !slices.Contains(args, b.Instance) {
			t.Fatal("replayed a measurement or lost receipt")
		}
		return json.Marshal(map[string]string{"Status": "Success", "CommandId": b.Command, "InstanceId": b.Instance, "StandardOutputContent": string(benchmarkSample(t, spec, 4))})
	})
	g := workloadGenerator{scope: liveInventoryScope{ProjectID: "prj-test1234", Profile: "qualification-test", Region: "us-east-2"}, runner: runner}
	data, err := g.measure(t.Context(), b.Instance, "", "", "", "", "", spec, c)
	if err != nil || calls != 1 || writes != 1 || !c.active.Benchmark.Complete() {
		t.Fatal(err, calls, writes)
	}
	if err := validateGeneratorOutput(data, g.scope.Region, spec.Row.Model, spec.Revision, spec.Campaign.Transformers, spec.Row.TokenizerBackend); err != nil {
		t.Fatal(err)
	}
	if _, err := g.measure(t.Context(), b.Instance, "", "", "", "", "", spec, c); err != nil || calls != 1 {
		t.Fatal("repeated a complete benchmark", err)
	}
	for _, mode := range []string{"unknown", "order", "pin", "partial", "private", "failure", "wrong-command"} {
		t.Run(mode, func(t *testing.T) {
			bad := b
			bad.Cells = slices.Clone(b.Cells)
			switch mode {
			case "unknown":
				bad.Command = ""
				bad.Submitting = true
			case "order":
				bad.Cells[0], bad.Cells[1] = bad.Cells[1], bad.Cells[0]
			case "pin":
				spec := spec
				spec.Revision = strings.Repeat("f", 40)
				if bad.checkCells(g.scope.Region, spec) == nil {
					t.Fatal("accepted revision drift")
				}
				return
			case "partial":
				bad.Cells = bad.Cells[:3]
				if _, err := bad.combine(g.scope.Region, spec); err == nil {
					t.Fatal("accepted incomplete benchmark")
				}
				return
			case "private":
				bad.Cells[0] = json.RawMessage(fmt.Sprintf("{\"prompt\":\"private\",%s", bad.Cells[0][1:]))
			case "failure":
				bad.Cells[0] = json.RawMessage(strings.Replace(string(bad.Cells[0]), "\"successes\":30", "\"successes\":29", 1))
			case "wrong-command":
				bad.Command = "invalid"
			}
			c.active.Benchmark = &bad
			if _, err := g.measure(t.Context(), b.Instance, "", "", "", "", "", spec, c); err == nil || calls != 1 {
				t.Fatal("invalid receipt caused replay")
			}
		})
	}
}

// A full five-cell run still uses one installation and one generator.
// Interrupt the second poll and verify exact persistence across a disk round trip.
func TestCampaignBenchmarkInterruptedPoll(t *testing.T) {
	specs, _, c := activeFixture(t)
	spec := specs[0]
	const instance = "i-1234567890abcdef0"
	const id = "11111111-2222-3333-4444-555555555555"
	scope := liveInventoryScope{ProjectID: "prj-test1234", Profile: "qualification-test", Region: "us-east-2"}
	c.holdActive = true
	c.scope = scope
	c.active = &campaignActive{Row: spec.Row.ID, Started: time.Now(), ServiceHash: strings.Repeat("b", 64), Benchmark: &benchmarkProgress{Run: strings.Repeat("c", 32), Instance: instance}}
	c.publish = func(cp *campaignPause) error { return (campaignResult{Savepoint: cp}).save(c.campaignDir) }
	submissions, installs, polls := 0, 0, 0
	var command string
	runner := livePreflightProcessFunc(func(ctx context.Context, name string, args ...string) ([]byte, error) {
		if name != "aws" || args[0] != "ssm" {
			t.Fatal("unexpected operation")
		}
		switch args[1] {
		case "describe-instance-information":
			return json.Marshal(map[string]any{"InstanceInformationList": []any{map[string]string{"InstanceId": instance, "PingStatus": "Online"}}})
		case "send-command":
			params := args[slices.Index(args, "--parameters")+1]
			if !strings.Contains(params, fmt.Sprintf(" --cell %d", submissions)) || !strings.Contains(params, "OPENAI_API_KEY") {
				t.Fatal("incorrect command selection")
			}
			if strings.Contains(params, "pip install") {
				installs++
			}
			submissions++
			command = fmt.Sprintf("%08d%s", submissions, id[8:])
			return json.Marshal(map[string]any{"Command": map[string]string{"CommandId": command}})
		case "get-command-invocation":
			polls++
			if !slices.Contains(args, command) {
				t.Fatal("wrong command")
			}
			if polls == 2 {
				return nil, errors.New("read failed (expired AWS credentials)")
			}
			return json.Marshal(map[string]string{"Status": "Success", "CommandId": command, "InstanceId": instance, "StandardOutputContent": string(benchmarkSample(t, spec, submissions-1))})
		}
		t.Fatal("unexpected AWS call")
		return nil, nil
	})
	g := workloadGenerator{scope: scope, runner: runner, account: "123456789012"}
	measure := func() error {
		_, err := g.measure(t.Context(), instance, "../../qualification/scripts/qualification_workload_measure.py", "http://example.invalid", "model", "arn:aws:secretsmanager:us-east-2:123456789012:secret:"+defaults.ProjectKeySecretName(scope.ProjectID, "key-test1234"), "", spec, c)
		return err
	}
	if err := measure(); !errors.Is(err, errActiveExpired) {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(filepath.Join(c.campaignDir, "campaign.json"))
	if err != nil {
		t.Fatal(err)
	}
	var result campaignResult
	if json.Unmarshal(raw, &result) != nil || result.Savepoint == nil {
		t.Fatal("lost benchmark")
	}
	c.active = result.Savepoint.Active
	binding, err := c.boundFiles(c.campaignDir, c.active)
	if err != nil || binding != result.Savepoint.Binding || len(c.active.Benchmark.Cells) != 1 || c.active.Benchmark.Command != command {
		t.Fatal("receipt drift after restart", err)
	}
	if err := measure(); err != nil {
		t.Fatal(err)
	}
	if submissions != 5 || polls != 6 || installs != 1 || !c.active.Benchmark.Complete() {
		t.Fatal(submissions, polls, installs)
	}
}
