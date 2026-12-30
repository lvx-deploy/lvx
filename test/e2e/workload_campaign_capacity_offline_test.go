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
	"slices"
	"testing"
	"time"

	"lvx-deploy/internal/deploy/inflight"
	"lvx-deploy/internal/planner"
	"lvx-deploy/internal/types"
	"lvx-deploy/internal/types/common"
	"lvx-deploy/internal/types/plan"
	"lvx-deploy/internal/types/state"
)

func TestQualificationZoneCoverage(t *testing.T) {
	all := []string{"us-east-1a", "us-east-1b", "us-east-1c", "us-east-1d", "us-east-1e", "us-east-1f"}
	for _, tc := range []struct {
		name                  string
		available, count      int
		actual, missing, fail bool
	}{
		{"six", 6, 4, false, false, false}, {"four", 4, 4, false, false, false}, {"three", 3, 3, false, false, false},
		{"short", 3, 4, false, false, true}, {"underplanned", 6, 3, false, false, true}, {"too few", 2, 2, false, false, true},
		{"missing second type", 6, 4, false, true, true}, {"actual subnet changed", 6, 4, true, true, true}, {"actual", 6, 4, true, false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var net *state.NetworkAWS
			if tc.actual {
				net = &state.NetworkAWS{}
				for _, zone := range all[2:] {
					net.Foundation.Subnets = append(net.Foundation.Subnets, state.NetworkSubnet{ID: "subnet-" + zone, AvailabilityZone: zone, Public: true})
				}
			}
			calls := 0
			runner := livePreflightProcessFunc(func(_ context.Context, _ string, args ...string) ([]byte, error) {
				if args[1] == "describe-availability-zones" {
					if tc.actual {
						t.Fatal("must use actual worker zones")
					}
					return json.Marshal(all[:tc.available])
				}
				calls++
				if tc.missing && slices.Contains(args, "Name=instance-type,Values=g6.2xlarge") {
					if tc.actual {
						return json.Marshal(all[:4])
					}
					return json.Marshal(all[:3])
				}
				return json.Marshal(all)
			})
			err := checkQualificationZones(t.Context(), runner, "test", "us-east-1", tc.count, net, []string{"g6.xlarge", "g6.xlarge", "g6.2xlarge"})
			if (err != nil) != tc.fail || !tc.fail && calls != 2 {
				t.Fatalf("err=%v calls=%d", err, calls)
			}
		})
	}
}

func TestCapacityRetrySchedule(t *testing.T) {
	for _, mode := range []string{"success", "exhaust", "unknown", "capture", "partial", "pause"} {
		t.Run(mode, func(t *testing.T) {
			launches, checks := 0, 0
			var waits []time.Duration
			err := retryCapacity(func() error {
				launches++
				if mode == "success" && launches == 3 {
					return nil
				}
				if mode == "unknown" {
					return errors.New("other launch error")
				}
				if mode == "capture" {
					return errors.Join(errWorkerCapacity, errors.New("disk"))
				}
				return errWorkerCapacity
			}, func(int) error {
				checks++
				if mode == "partial" {
					return errors.New("worker active")
				}
				return nil
			},
				func(d time.Duration) error {
					waits = append(waits, d)
					if mode == "pause" {
						return errCapacityPause
					}
					return nil
				})
			switch mode {
			case "success":
				if err != nil || launches != 3 || checks != 2 || !slices.Equal(waits, []time.Duration{2 * time.Minute, 5 * time.Minute}) {
					t.Fatal(err, launches, checks, waits)
				}
			case "exhaust":
				if err != errCapacityExhausted || launches != 5 || checks != 5 || !slices.Equal(waits, []time.Duration{2 * time.Minute, 5 * time.Minute, 10 * time.Minute, 15 * time.Minute}) {
					t.Fatal(err, launches, checks, waits)
				}
			case "pause":
				if err != errCapacityPause || launches != 1 || checks != 1 {
					t.Fatal(err)
				}
			default:
				if err == nil || launches != 1 || len(waits) != 0 || mode != "partial" && checks != 0 {
					t.Fatal(err, launches, checks, waits)
				}
			}
		})
	}
}

func TestCapacityWaitControls(t *testing.T) {
	b := ohioBudget()
	if err := waitForCapacity(t.Context(), b, 0); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if !errors.Is(waitForCapacity(ctx, b, time.Hour), context.Canceled) {
		t.Fatal("ignored cancellation")
	}
	b.window = &workWindow{record: windowRecord{Deadline: b.WorkDeadline, Requested: "pause"}}
	if waitForCapacity(t.Context(), b, time.Second) != errCapacityPause {
		t.Fatal("ignored pause")
	}
	b.window.record.Requested = "abort"
	if waitForCapacity(t.Context(), b, time.Second) != errOperatorAbort {
		t.Fatal("ignored abort")
	}
	b = ohioBudget()
	b.WorkDeadline = time.Now().Add(-time.Minute)
	if waitForCapacity(t.Context(), b, 0) == nil {
		t.Fatal("ignored deadline")
	}
}

func TestCapacityBaseline(t *testing.T) {
	env := campaignEnv(t)
	env[envCampaignRows] = "compact,mistral"
	specs, _, err := loadSharedRows(func(k string) string { return env[k] })
	if err != nil {
		t.Fatal(err)
	}
	for _, mode := range []string{"safe", "worker", "ambiguous", "unrelated", "changed", "artifact", "activity", "partial", "task", "wrong count", "Virginia partial launch"} {
		t.Run(mode, func(t *testing.T) {
			specs := specs
			if mode == "Virginia partial launch" {
				env[envCampaignRows] = "gemma,large,llama"
				env[EnvE2EAWSRequireHuggingFace] = "1"
				env[EnvE2EAWSMaxGVTvCPUs] = "32"
				var err error
				specs, _, err = loadSharedRows(func(k string) string { return env[k] })
				if err != nil {
					t.Fatal(err)
				}
			}
			var p plan.Project
			p.Network.Foundation.ZoneCount = 3
			s := state.Project{ActiveDeployment: &state.ActiveDeployment{}}
			for i, id := range []string{"img-test1234", "img-test5678"} {
				im := qualificationImageFixture(specs[i])
				im.ID, im.ModelID, im.Name = id, "mdl-"+id[4:], "qual-"+specs[i].Row.ID
				p.Images = append(p.Images, im)
				s.Images = append(s.Images, state.Image{Component: state.ComponentID(id), ModelID: im.ModelID, InstanceType: im.InstanceType, Status: state.ImageStatusBuilding})
				s.Models = append(s.Models, state.Model{Component: state.ComponentID(im.ModelID), Status: state.ModelStatusStaging})
				s.ActiveDeployment.Scope = append(s.ActiveDeployment.Scope, state.DeploymentOperation{Kind: common.ComponentKindImage, ID: id, Action: "apply"})
			}
			s.Images[0].Status = state.ImageStatusError
			s.Images[0].Build = state.ImageBuild{TaskID: "task", Status: common.StagingTaskStatusFailed, Phase: common.StagingPhaseWarming, Error: &common.StagingError{Retryable: true, Message: "RunInstances failed: insufficient instance capacity in all 3 public subnet(s) tried: api error InsufficientInstanceCapacity: unavailable"}}
			expected := slices.Clone(p.Images)
			switch mode {
			case "worker":
				s.Images[1].Build.Worker = &common.StagingWorkerSnapshot{}
			case "ambiguous":
				s.Images[0].Build.Error.Message = "InsufficientInstanceCapacity"
			case "unrelated":
				s.ActiveDeployment.Scope[0].Kind = common.ComponentKindService
			case "changed":
				p.Images[0].InstanceType = "g5.xlarge"
			case "artifact":
				s.Images[0].Build.Destination.AMIID = "ami-created"
			case "activity":
				s.Models[1].Staging.QueueURI = "queue"
			case "partial":
				s.Images[1].Status = state.ImageStatusReady
			case "task":
				s.Images[1].Build.TaskID = "ambiguous"
			case "Virginia partial launch":
				p.Network.Foundation.ZoneCount = 4
				s.Images[0].Build.Error.Message = "RunInstances failed: insufficient instance capacity in all 4 public subnet(s) tried: api error InsufficientInstanceCapacity: unavailable"
				s.Images[1].Build.TaskID = "known-task"
				s.Images[1].Build.Worker = &common.StagingWorkerSnapshot{InstanceID: "known-worker", InstanceType: "g6e.4xlarge"}
				if p.Images[0].InstanceType != "g6e.2xlarge" || p.Images[1].InstanceType != "g6e.4xlarge" {
					t.Fatal("unexpected Virginia hardware")
				}
			case "wrong count":
				p.Network.Foundation.ZoneCount = 4
			}
			x, y, err := capacityBaseline(p, s, expected)
			if mode != "safe" {
				if err == nil {
					t.Fatal("unsafe retry")
				}
				return
			}
			if err != nil || len(x.Images)+len(y.Images)+len(y.Models) != 0 || y.ActiveDeployment != nil || s.ActiveDeployment == nil || len(s.Images) != 2 {
				t.Fatal("projection failed", err)
			}
			p.Network.Foundation.Cidr = "10.0.0.0/16"
			p.Network.Edge.Enabled = true
			p.Network.Edge.Egress.NAT.Mode = "single"
			s.Provider.AWS = &state.ProviderAWS{AutomationRoleARN: "role"}
			s.Network = state.Network{Status: state.NetworkStatusReady, AWS: &state.NetworkAWS{Foundation: state.NetworkAWSFoundation{VPC: state.NetworkVPC{ID: "vpc"}, Subnets: []state.NetworkSubnet{{ID: "subnet"}}}, Edge: state.NetworkAWSEdge{LoadBalancer: &state.NetworkLoadBalancer{ARN: "lb"}}}}
			c := sharedWorkloadProject{concurrency: 2, specs: specs, models: map[string]string{}, ready: map[string]campaignImage{}}
			cp := &campaignPause{Reason: saveCapacity, Pending: 2, NAT: "nat", Binding: "binding"}
			if err := c.restoreCapacity(p, s, cp); err != nil {
				t.Fatal(err)
			}
			if c.baseline.nat != "nat" || c.baseline.vpc != "vpc" || len(c.capacity.images) != 2 || len(c.ready) != 0 {
				t.Fatal("lost pending images or network")
			}
			builds := map[string]string{}
			for _, im := range c.capacity.images {
				builds[im.ID] = im.InstanceType
			}
			if _, err := summarizeApprovedGPUPlan(p, s, "", builds); err == nil {
				t.Fatal("ordinary preflight accepted repeated images")
			}
			if summary, err := summarizeApprovedGPUPlan(p, y, "", builds); err != nil || summary.MaximumInstances != 2 {
				t.Fatal("retry failed to account for both workers", err)
			}
			msg := s.Images[0].Build.Error.Message
			if !capacityLaunchFailure(&CmdResult{ExitCode: 1, Output: msg}) || capacityLaunchFailure(&CmdResult{ExitCode: 1, Output: "unrelated error"}) || capacityLaunchFailure(&CmdResult{ExitCode: 1, Output: msg + " resume in-flight deployment watch"}) {
				t.Fatal("incorrect launch error classification")
			}
		})
	}
}

func TestCampaignCapacityPauseAndResume(t *testing.T) {
	for _, mode := range []string{"approved", "unapproved", "verification fails", "write fails", "cleanup"} {
		t.Run(mode, func(t *testing.T) {
			specs, b, c := activeFixture(t)
			c.ready = nil
			var saved campaignResult
			var setup, cleanup, services int
			ids := []string{specs[0].Row.ID, specs[1].Row.ID}
			a := campaignActions{owner: c, pauseCapacity: mode != "unapproved",
				setup: func(context.Context) error { setup++; return nil },
				build: func(_ context.Context, _ []workloadMatrixSpec, m measureBuildPhase) error {
					if e := m(phaseImages, ids, func() error { return errWorkerCapacity }); e != errWorkerCapacity {
						return e
					}
					if e := c.publish(&campaignPause{Reason: saveCapacity, Pending: 2}); e != nil {
						return e
					}
					return errCapacityExhausted
				},
				checkpoint: func(_ context.Context, reason string) (*campaignPause, error) {
					if mode == "verification fails" {
						return nil, errors.New("worker present")
					}
					return &campaignPause{Reason: reason, Pending: 2}, nil
				},
				save: func(r campaignResult) error {
					if mode == "write fails" && r.Pause != nil {
						return errors.New("disk")
					}
					saved = r
					return nil
				},
				row:      func(context.Context, workloadMatrixSpec) (string, error) { services++; return "PASS", nil },
				teardown: func(context.Context) error { cleanup++; return nil },
			}
			err := executeCampaign(t.Context(), "candidate", specs, b, a)
			if mode != "approved" && mode != "cleanup" {
				if err == nil || saved.Pause != nil || cleanup != 1 || services != 0 {
					t.Fatal("expected cleanup", err)
				}
				return
			}
			if !errors.Is(err, errCampaignPaused) || saved.Pause == nil || saved.Pause.Reason != saveCapacity || cleanup != 0 || services != 0 {
				t.Fatal("expected pause", err)
			}
			prior := saved
			prior.Phases = append(prior.Phases, campaignPhase{Name: "retained project verification", Status: "PASS"})
			a.previous = &prior
			a.cleanupOnly = mode == "cleanup"
			a.build = func(_ context.Context, rows []workloadMatrixSpec, m measureBuildPhase) error {
				if len(rows) != 2 || a.cleanupOnly {
					t.Fatal("wrong batch")
				}
				return m(phaseImages, ids, func() error { return nil })
			}
			err = executeCampaign(t.Context(), "candidate", specs, b, a)
			if err != nil || setup != 1 || cleanup != 1 || (a.cleanupOnly && services != 0) || (!a.cleanupOnly && services != 2) {
				t.Fatal(err, setup, cleanup, services)
			}
		})
	}
}

// Replaying the original two-image intent cannot guarantee a watch-only
// session. A ready model makes the rejected sibling independently actionable.
func TestCampaignVirginiaSession(t *testing.T) {
	project := &types.Project{Assets: types.ProjectAssets{
		Images:      []plan.Image{{Component: plan.Component{ID: "img-large"}, ModelID: "mdl-large"}, {Component: plan.Component{ID: "img-gemma", OnDeploy: common.ActionCreate}, ModelID: "mdl-gemma"}},
		StateImages: []state.Image{{Component: state.ComponentID("img-large"), Status: state.ImageStatusBuilding}, {Component: state.ComponentID("img-gemma"), Status: state.ImageStatusError}},
		StateModels: []state.Model{{Component: state.ComponentID("mdl-large"), Status: state.ModelStatusReady}, {Component: state.ComponentID("mdl-gemma"), Status: state.ModelStatusReady}},
	}}
	deployed := &types.Project{Assets: types.ProjectAssets{StateImages: project.Assets.StateImages, StateModels: project.Assets.StateModels}}
	ops, err := planner.BuildExecutionPlan(project, deployed, planner.ExecutionPlanOptions{Mode: planner.PlanModeLocal})
	if err != nil {
		t.Fatal(err)
	}
	report := inflight.Report{ImageBuilds: []inflight.Item{{Kind: inflight.KindImageBuild, ID: "img-large"}}}
	if inflight.ClassifyDeploySession(ops, report, project) != inflight.SessionBlocked {
		t.Fatal("review partial launch policy before allowing watch")
	}
}
