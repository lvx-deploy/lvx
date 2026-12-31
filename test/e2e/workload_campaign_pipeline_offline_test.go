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
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"lvx-deploy/internal/defaults"
	"lvx-deploy/internal/repository"
	"lvx-deploy/internal/types/common"
	"lvx-deploy/internal/types/plan"
	"lvx-deploy/internal/types/state"
)

func TestCampaignPipelineOrder(t *testing.T) {
	for _, mode := range []string{"overlap", "defer", "interrupted", "unsafe", "isolated failure"} {
		t.Run(mode, func(t *testing.T) {
			specs, b, c := activeFixture(t)
			c.pipeline, c.holdActive = true, true
			_, dir := writeLivePreflightFixture(t, 0)
			c.repo = repository.NewWithPaths(filepath.Join(dir, defaults.PlanFileName), filepath.Join(dir, defaults.StateFileName))
			s, readErr := c.repo.ReadState()
			if readErr != nil {
				t.Fatal(readErr)
			}
			c.project = liveAWSProject{Dir: dir, ProjectID: s.ID, Name: s.Name, AccountID: s.Provider.AWS.AccountID, Region: s.Provider.AWS.Region}
			var log []string
			var disk campaignResult
			var starts int
			a := campaignActions{pipeline: true, owner: c, retain: "on-sso-expiry",
				admit:         func(context.Context, []workloadMatrixSpec) (int, error) { return 1, nil },
				beforeService: func(context.Context) error { return nil },
				checkpoint:    func(context.Context, string) (*campaignPause, error) { t.Fatal("unexpected pause"); return nil, nil },
				setup:         func(context.Context) error { log = append(log, "setup"); return nil },
				save:          func(r campaignResult) error { r.Rows = slices.Clone(r.Rows); disk = r; return nil },
				teardown:      func(context.Context) error { log = append(log, "cleanup"); return nil },
				build: func(_ context.Context, rows []workloadMatrixSpec, _ measureBuildPhase) error {
					if len(rows) != 1 {
						t.Fatal("waited for all builds")
					}
					log = append(log, "build "+rows[0].Row.ID)
					return nil
				},
				row: func(_ context.Context, s workloadMatrixSpec) (string, error) {
					log = append(log, "serve "+s.Row.ID)
					if s.Row.ID != specs[0].Row.ID {
						return "PASS", nil
					}
					if c.next == nil || c.next.Row.ID != specs[1].Row.ID {
						t.Fatal("missing next image")
					}
					if mode == "defer" {
						c.repo = nil
						return "PASS", nil
					}
					if mode == "unsafe" {
						c.repo = nil
						return "BLOCKED", errors.New("uncertain shared state")
					}
					now := time.Now().UTC()
					if c.active == nil {
						starts++
						log = append(log, "detach")
						if err := c.reportBuild("IN PROGRESS", now); err != nil {
							t.Fatal(err)
						}
						delete(c.ready, "second")
						c.active = &campaignActive{Row: s.Row.ID, Started: now, Passed: passedSteps(s.Row, 7), ServiceHash: strings.Repeat("a", 64)}
						worker := &campaignActive{Row: c.next.Row.ID, Started: now, ResumeChecked: true, Build: []concurrentImageIdentity{{ImageID: "second", WorkerInstance: "i-12345678", LogGroup: "g", LogStream: "s", TaskID: "task"}}}
						if err := c.saveWorker(worker); err != nil {
							t.Fatal(err)
						}
						if mode == "interrupted" {
							return "IN PROGRESS", errActiveExpired
						}
					}
					log = append(log, "join")
					c.repo = nil // no real project teardown in this scheduler fixture
					if err := c.reportBuild("PASS", now); err != nil {
						t.Fatal(err)
					}
					c.active = nil
					if mode == "isolated failure" {
						return "FAIL", nil
					}
					return "PASS", nil
				},
			}
			run := func() error { return executeCampaign(t.Context(), "commit", specs, b, a) }
			err := run()
			if mode == "interrupted" {
				if !errors.Is(err, errActiveHeld) || disk.Savepoint == nil || disk.Savepoint.Active.Prefetch == nil {
					t.Fatalf("lost worker %v", err)
				}
				prior := disk
				prior.Pause, prior.Savepoint = prior.Savepoint, nil
				a.previous = &prior
				err = run()
			}
			if (err != nil) != (mode == "unsafe" || mode == "isolated failure") {
				t.Fatalf("unexpected outcome %v %v", log, err)
			}
			want := []string{"setup", "build general-g5", "serve general-g5"}
			switch mode {
			case "unsafe":
			case "defer":
				want = append(want, "build general-g6", "serve general-g6")
			default:
				if starts != 1 {
					t.Fatal("launched duplicate worker")
				}
				want = append(want, "detach")
				if mode == "interrupted" {
					want = append(want, "serve general-g5")
				}
				want = append(want, "join", "serve general-g6")
			}
			if !slices.Equal(log, append(want, "cleanup")) {
				t.Fatalf("incorrect ordering %v", log)
			}
		})
	}
}

func TestCampaignPipelineCapacity(t *testing.T) {
	specs, _, _ := activeFixture(t)
	usage := liveGVTUsage{used: 4, vcpus: map[string]int{"g5.xlarge": 4, "g6.2xlarge": 8}}
	for _, used := range []int{4, 8, 9, 0} {
		usage.used = used
		ok, err := pipelineCapacity(usage, specs[0], specs[1], 16)
		if ok != (used == 4 || used == 8) || (err != nil) != (used == 0) {
			t.Fatalf("usage %d %t %v", used, ok, err)
		}
	}
	env := campaignEnv(t)
	env[envPipeline] = "1"
	env[envBuildConcurrency] = "1"
	if _, _, err := loadSharedRows(func(k string) string { return env[k] }); err == nil {
		t.Fatal("unapproved concurrency")
	}
}

func TestCampaignPipelineGPUPlan(t *testing.T) {
	worker := livePreflightImage("img-new")
	worker.OnDeploy = common.ActionCreate
	typ := "g6.2xlarge"
	svc := plan.Service{Component: plan.ComponentID("srv-one"), InstanceType: typ, GPU: &plan.ImageGPU{Count: 1, InstanceType: typ}, Scaling: plan.ServiceScaling{MinInstances: 1, MaxInstances: 1}}
	current := state.Service{Component: state.Component{ID: svc.ID}, Status: state.ServiceStatusActive, AWS: &state.ServiceAWS{ReconciledScaling: &state.ServiceReconciledScaling{MinInstances: 1, MaxInstances: 1}}}
	p := plan.Project{Images: []plan.Image{worker}, Services: []plan.Service{svc}}
	s := state.Project{Services: []state.Service{current}}
	types := map[string]string{worker.ID: worker.InstanceType}
	summary, err := summarizeCampaignGPUPlan(p, s, typ, types, svc.ID)
	if err != nil || summary.MaximumInstances != 2 || summary.PendingGPUInstances != 1 || summary.ImageBuildWorkers != 1 {
		t.Fatal(summary, err)
	}
	if _, err = summarizeApprovedGPUPlan(p, s, typ, types); err == nil {
		t.Fatal("batch mode accepted active service")
	}
	for _, change := range []func(*plan.Project, *state.Project){
		func(p *plan.Project, s *state.Project) { p.Services[0].Scaling.MaxInstances = 2 },
		func(p *plan.Project, s *state.Project) { p.Services[0].OnDeploy = common.ActionUpdate },
		func(p *plan.Project, s *state.Project) { s.Services[0].ID = "srv-other" },
		func(p *plan.Project, s *state.Project) { s.Services[0].Status = state.ServiceStatusDeploying },
		func(p *plan.Project, s *state.Project) { p.Images = append(p.Images, worker) },
		func(p *plan.Project, s *state.Project) { p.Images[0].OnDeploy = common.ActionDelete },
	} {
		pp, ss := p, s
		pp.Services, pp.Images, ss.Services = slices.Clone(p.Services), slices.Clone(p.Images), slices.Clone(s.Services)
		change(&pp, &ss)
		if _, err := summarizeCampaignGPUPlan(pp, ss, typ, types, svc.ID); err == nil {
			t.Fatal("accepted unrelated or unbounded operation")
		}
	}
}

func TestCampaignAutomaticSchedule(t *testing.T) {
	for _, tc := range []struct {
		name, mode, workers, retain string
		rows, wantWorkers           int
		auto, invalid               bool
	}{
		{"default", "", "", "", 3, 2, true, false},
		{"limited", "", "1", "", 3, 1, true, false},
		{"one row", "", "", "", 1, 2, false, false},
		{"isolated", "0", "2", "", 3, 2, false, false},
		{"build only", "", "", "after-builds", 3, 2, false, false},
		{"conflict", "1", "1", "", 3, 0, false, true},
		{"unknown", "yes", "", "", 3, 0, false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			env := map[string]string{envPipeline: tc.mode, envBuildConcurrency: tc.workers, envCampaignRetain: tc.retain}
			workers, auto, err := campaignSchedule(func(k string) string { return env[k] }, tc.rows)
			if (err != nil) != tc.invalid || auto != tc.auto || workers != tc.wantWorkers {
				t.Fatalf("workers %d automatic %t error %v", workers, auto, err)
			}
		})
	}
}

func TestCampaignPipelineRemainingRows(t *testing.T) {
	for _, tc := range []struct {
		mode, workers string
		used          int
		deferNext     bool
		want          string
	}{
		{"", "", 0, false, "build large,gemma;serve large;concurrent llama;serve gemma;serve llama"},
		{"", "", 16, false, "build large;serve large;concurrent gemma;serve gemma;concurrent llama;serve llama"},
		{"", "", 0, true, "build large,gemma;serve large;serve gemma;build llama;serve llama"},
		{"0", "", 0, false, "build large,gemma;build llama;serve large;serve gemma;serve llama"},
		{"", "1", 0, false, "build gemma;serve gemma;build large;serve large;build llama;serve llama"},
		{"", "1", 0, false, "build large;serve large;build gemma;serve gemma;build llama;serve llama"},
	} {
		t.Run(tc.want, func(t *testing.T) {
			env := campaignEnv(t)
			env[envCampaignRows] = "large,gemma,llama"
			if strings.HasPrefix(tc.want, "build gemma;") {
				env[envCampaignRows] = "gemma,large,llama"
			}
			env[EnvE2EAWSRequireHuggingFace] = "1"
			env[EnvE2EAWSMaxGVTvCPUs] = "32"
			env[envPipeline], env[envBuildConcurrency] = tc.mode, tc.workers
			get := func(k string) string { return env[k] }
			specs, b, err := loadSharedRows(get)
			if err != nil {
				t.Fatal(err)
			}
			c := &sharedWorkloadProject{specs: specs, ceiling: 32}
			c.concurrency, c.pipeline, err = campaignSchedule(get, len(specs))
			if err != nil {
				t.Fatal(err)
			}
			capacity := liveGVTUsage{used: tc.used, vcpus: map[string]int{"g6e.4xlarge": 16, "g6e.2xlarge": 8, "g5.2xlarge": 8}}
			var saved campaignResult
			var events []string
			ready := 0
			a := campaignActions{pipeline: c.pipeline, owner: c, setup: func(context.Context) error { return nil }, teardown: func(context.Context) error { return nil },
				save:     func(r campaignResult) error { saved = r; return nil },
				snapshot: func(reason string) (*campaignPause, error) { return &campaignPause{Reason: reason, Built: ready}, nil },
				admit: func(_ context.Context, rows []workloadMatrixSpec) (int, error) {
					batch, err := nextCampaignBatch(rows, capacity, c.concurrency, c.ceiling)
					return len(batch), err
				},
				build: func(_ context.Context, batch []workloadMatrixSpec, measure measureBuildPhase) error {
					var ids []string
					for _, s := range batch {
						ids = append(ids, s.Row.ID)
					}
					events = append(events, "build "+strings.Join(ids, ","))
					if err := measure(phaseImages, ids, func() error { ready += len(ids); return nil }); err != nil {
						return err
					}
					return measure(phaseVerify, ids, func() error { return nil })
				},
				row: func(_ context.Context, s workloadMatrixSpec) (string, error) {
					if ready < 1 {
						t.Fatal("service without verified image")
					}
					events = append(events, "serve "+s.Row.ID)
					if c.next != nil && !tc.deferNext {
						start := time.Now()
						events = append(events, "concurrent "+c.next.Row.ID)
						if err := c.reportBuild("IN PROGRESS", start); err != nil {
							t.Fatal(err)
						}
						// The new receipt must bind the next queued ID even with
						// two verified AMIs and a live service in the project.
						r := saved
						now := time.Now()
						worker := &campaignActive{Row: c.next.Row.ID, Started: now, Build: []concurrentImageIdentity{{ImageID: "img-next", WorkerInstance: "i-12345678", TaskID: "task", LogGroup: "group", LogStream: "stream"}}}
						r.Pause = &campaignPause{Reason: saveService, Served: c.served, Built: ready, At: now, Active: &campaignActive{Row: s.Row.ID, Started: start, ServiceHash: strings.Repeat("a", 64), Passed: passedSteps(s.Row, 7), Prefetch: worker}}
						if err := validatePauseHistory(r, specs); err != nil {
							t.Fatal(err)
						}
						worker.Row = s.Row.ID
						if validatePauseHistory(r, specs) == nil {
							t.Fatal("accepted out-of-order queued worker")
						}
						if err := c.reportBuild("PASS", start); err != nil {
							t.Fatal(err)
						}
						ready++
					}
					ready--
					return "PASS", nil
				},
			}
			if err = executeCampaign(t.Context(), env[envCampaignCommit], specs, b, a); err != nil || saved.Teardown != "PASS" || saved.Builds != "PASS" || ready != 0 || strings.Join(events, ";") != tc.want {
				t.Fatal("incorrect scheduling", err, events)
			}
		})
	}
}

func TestCampaignPipelineWorkerRecovery(t *testing.T) {
	specs, _, _ := activeFixture(t)
	next := specs[1]
	img := qualificationImageFixture(next)
	img.ID, img.Name, img.ModelID = "img-next", "qual-"+next.Row.ID, "mdl-original"
	other := plan.Image{Component: plan.ComponentID("img-serving"), ModelID: img.ModelID}
	p := plan.Project{Images: []plan.Image{img, other}, Models: []plan.Model{{Component: plan.ComponentID(img.ModelID)}}}
	worker := &common.StagingWorkerSnapshot{InstanceID: "i-12345678", LogGroupName: "group", LogStreamName: "stream"}
	s := state.Project{Images: []state.Image{
		{Component: state.Component{ID: img.ID}, ModelID: img.ModelID, InstanceType: img.InstanceType, Status: state.ImageStatusBuilding, Build: state.ImageBuild{TaskID: "task", Status: common.StagingTaskStatusRunning, Worker: worker}},
		{Component: state.Component{ID: other.ID}, ModelID: other.ModelID, Status: state.ImageStatusReady},
	}, Models: []state.Model{{Component: state.Component{ID: img.ModelID}}}}
	w := &campaignActive{Row: next.Row.ID, Build: []concurrentImageIdentity{{ImageID: img.ID, WorkerInstance: worker.InstanceID, LogGroup: "group", LogStream: "stream", TaskID: "task"}}}
	before := activeDigest([]any{p, s})
	bp, bs, got, err := splitPrefetch(p, s, w, next, 1, nil)
	if err != nil || got.ID != img.ID || len(bp.Models) != 1 || len(bs.Models) != 1 || len(bp.Images) != 1 || bp.Images[0].ID != other.ID || len(bs.Images) != 1 || bs.Images[0].ID != other.ID || before != activeDigest([]any{p, s}) {
		t.Fatal("failed to isolate exact worker on copies", err)
	}
	// A second verified AMI may be queued behind the active service.
	p.Images = append(p.Images, plan.Image{Component: plan.ComponentID("img-ready")})
	s.Images = append(s.Images, state.Image{Component: state.Component{ID: "img-ready"}, Status: state.ImageStatusReady})
	if _, _, _, err = splitPrefetch(p, s, w, next, 1, nil); err == nil {
		t.Fatal("unrecorded sibling")
	}
	if bp, bs, _, err = splitPrefetch(p, s, w, next, 2, nil); err != nil || len(bp.Images) != 2 || len(bs.Images) != 2 {
		t.Fatal("lost queued AMI", err)
	}
	s.Images[2].Status = state.ImageStatusBuilding
	if _, _, _, err = splitPrefetch(p, s, w, next, 2, nil); err == nil {
		t.Fatal("accepted a second worker while serving")
	}
	p.Images, s.Images = p.Images[:2], s.Images[:2]
	worker.InstanceID = "i-87654321"
	if _, _, _, err = splitPrefetch(p, s, w, next, 1, nil); err == nil {
		t.Fatal("adopted replacement worker")
	}
	worker.InstanceID = "i-12345678"
	s.Images[0].InstanceType = "unapproved"
	if _, _, _, err = splitPrefetch(p, s, w, next, 1, nil); err == nil {
		t.Fatal("adopted changed hardware")
	}
}

func TestCampaignAutomaticResumeReadyQueue(t *testing.T) {
	env := campaignEnv(t)
	env[envCampaignRows] = "large,gemma,llama"
	env[EnvE2EAWSRequireHuggingFace] = "1"
	env[EnvE2EAWSMaxGVTvCPUs] = "32"
	specs, b, err := loadSharedRows(func(k string) string { return env[k] })
	if err != nil {
		t.Fatal(err)
	}
	for _, served := range []int{0, 1, 2} {
		prior := campaignResult{Pipeline: true, BuildConcurrency: 2, Builds: "IN PROGRESS", Setup: "PASS", Teardown: "NOT RUN",
			Pause: &campaignPause{Reason: saveReset, Built: 2 - served, Served: served}}
		if served == 0 {
			prior.Pause.Reason = saveVerified
		}
		for i, s := range specs {
			status := "NOT RUN"
			if i < served {
				status = "PASS"
			}
			prior.Rows = append(prior.Rows, workloadResult{ID: s.Row.ID, Status: status})
		}
		var log []string
		a := campaignActions{pipeline: true, previous: &prior,
			setup: func(context.Context) error { t.Fatal("repeated setup"); return nil },
			admit: func(_ context.Context, rows []workloadMatrixSpec) (int, error) {
				if len(rows) != 1 || rows[0].Row.ID != "llama" {
					t.Fatal("repeated verified build")
				}
				return 1, nil
			},
			build: func(_ context.Context, rows []workloadMatrixSpec, _ measureBuildPhase) error {
				log = append(log, "build "+rows[0].Row.ID)
				return nil
			},
			row: func(_ context.Context, s workloadMatrixSpec) (string, error) {
				log = append(log, "serve "+s.Row.ID)
				return "PASS", nil
			},
			save:     func(campaignResult) error { return nil },
			teardown: func(context.Context) error { log = append(log, "cleanup"); return nil },
		}
		want := []string{"serve large", "serve gemma", "build llama", "serve llama", "cleanup"}
		if e := executeCampaign(t.Context(), env[envCampaignCommit], specs, b, a); e != nil || !slices.Equal(log, want[served:]) {
			t.Fatalf("resume after %d rows: %v %v", served, log, e)
		}
	}
}

func TestCampaignAutomaticStagingAfterReset(t *testing.T) {
	env := campaignEnv(t)
	env[envCampaignRows] = "compact,general-g5,general-g6"
	specs, _, err := loadSharedRows(func(k string) string { return env[k] })
	if err != nil {
		t.Fatal(err)
	}
	r := campaignResult{Pipeline: true, BuildConcurrency: 2, Builds: "IN PROGRESS", Setup: "PASS", Teardown: "NOT RUN", Pause: &campaignPause{Reason: saveStage, Served: 1},
		Rows: []workloadResult{{ID: "compact", Status: "PASS"}, {ID: "general-g5", Status: "NOT RUN"}, {ID: "general-g6", Status: "NOT RUN"}}}
	if err := validatePauseHistory(r, specs); err != nil {
		t.Fatal(err)
	}
	specs[2].Revision = strings.Repeat("c", 40)
	if validatePauseHistory(r, specs) == nil {
		t.Fatal("accepted a changed shared staging pin")
	}
}
