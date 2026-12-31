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
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"lvx-deploy/internal/defaults"
	"lvx-deploy/internal/planner"
	"lvx-deploy/internal/repository"
	"lvx-deploy/internal/types/common"
	"lvx-deploy/internal/types/plan"
	"lvx-deploy/internal/types/state"
)

func TestCampaignOverlapRecovery(t *testing.T) {
	const original, second, other = "i-1234567890abcdef0", "i-1234567890abcdef1", "i-1234567890abcdef2"
	one := overlapFleet{1, 1, 1, []string{original}, true, true}
	two := overlapFleet{2, 2, 2, []string{original, second}, true, true}
	for _, phase := range []overlapPhase{fleetOriginal, fleetSuspended, fleetUpEdit, fleetUpRequest, fleetSecond, fleetHealthy, fleetReviewed, fleetTested, fleetDownEdit, fleetDownRequest, fleetOne, fleetOneTested, fleetRestoring, fleetRestored} {
		t.Run(string(phase), func(t *testing.T) {
			o := overlapProgress{Phase: phase, Original: original}
			f := one
			switch phase {
			case fleetOriginal:
				f.Suspended = false
			case fleetSuspended, fleetUpEdit:
			case fleetUpRequest:
				if o.reconcile(one) != nil {
					t.Fatal("lost pre-submit state")
				}
				f = two
			case fleetOne, fleetOneTested, fleetRestoring, fleetRestored:
				o.Second, o.Survivor = second, second
				f.IDs = []string{second}
				f.Suspended = phase != fleetRestored
			default:
				o.Second = second
				f = two
				if phase == fleetDownRequest && o.reconcile(one) != nil {
					t.Fatal("lost completed downscale")
				}
			}
			if err := o.reconcile(f); err != nil {
				t.Fatal(err)
			}
			drift := f
			drift.IDs = []string{other}
			if o.reconcile(drift) == nil {
				t.Fatal("accepted replacement")
			}
			drift.IDs = []string{original, second, other}
			if o.reconcile(drift) == nil {
				t.Fatal("accepted extra capacity")
			}
			drift = f
			drift.Max++
			if o.reconcile(drift) == nil {
				t.Fatal("accepted changed maximum")
			}
			o.WasSuspended = true
			f.Suspended = false
			if o.reconcile(f) == nil {
				t.Fatal("lost preexisting suspension")
			}
		})
	}
}

func TestCampaignMediaReattachment(t *testing.T) {
	const instance = "i-1234567890abcdef0"
	const receipt = "11111111-2222-3333-4444-555555555555"
	const ready = "READY 172.17.0.1"
	for _, tt := range []struct {
		phase, command, out  string
		wantCalls, wantProbe int
		fail                 bool
	}{
		{"starting", receipt, ready, 2, 1, false}, {"starting", "", ready, 2, 1, false}, {"ready", "", ready, 2, 1, false},
		{"checked", "", "CLEAN", 1, 0, false}, {"stopping", receipt, "CLEAN", 0, 0, false}, {"stopping", "", "CLEAN", 1, 0, false},
		{"clean", "", "", 0, 0, false}, {"stopping", receipt, "HIT", 0, 0, true}, {"ready", "", "HIT", 1, 0, true}, {"stopping", "invalid", "CLEAN", 0, 0, true},
	} {
		t.Run(tt.phase, func(t *testing.T) {
			_, _, c := activeFixture(t)
			c.publish = func(cp *campaignPause) error { return nil }
			c.scope = liveInventoryScope{ProjectID: "prj-test1234", Region: "us-west-2", Profile: "qualification-test"}
			run := strings.Repeat("a", 32)
			c.active = &campaignActive{Media: &mediaProgress{Run: run, Phase: tt.phase, Command: tt.command}}
			calls, probes := 0, 0
			out := tt.out
			c.runner = livePreflightProcessFunc(func(_ context.Context, _ string, args ...string) ([]byte, error) {
				switch args[1] {
				case "send-command":
					calls++
					payload := strings.Join(args, " ")
					if strings.Contains(payload, "mkdir ") || !strings.Contains(payload, run) {
						t.Fatal("started a new receiver or changed original run")
					}
					if strings.Contains(payload, "pidfd_send_signal") {
						out = "CLEAN"
					}
					return json.Marshal(map[string]any{"Command": map[string]string{"CommandId": receipt}})
				case "get-command-invocation":
					if !slices.Contains(args, instance) || !slices.Contains(args, receipt) {
						t.Fatal("wrong command")
					}
					return json.Marshal(map[string]string{"Status": "Success", "InstanceId": instance, "CommandId": receipt, "StandardOutputContent": out})
				default:
					return nil, fmt.Errorf("unexpected operation")
				}
			})
			err := c.runMedia(t.Context(), instance, strings.Repeat("b", 32), func(url string) error { probes++; return nil })
			if (err != nil) != tt.fail || calls != tt.wantCalls || probes != tt.wantProbe || (!tt.fail && c.active.Media.Phase != "clean") {
				t.Fatalf("calls=%d probes=%d err=%v", calls, probes, err)
			}
		})
	}
}

func TestCampaignNetworkAndTeardownHandoff(t *testing.T) {
	specs, b, c := activeFixture(t)
	p := plan.Project{ID: "prj-test1234", Name: "qa"}
	p.Network.Foundation = plan.NetworkFoundation{Cidr: "10.81.0.0/16", ZoneCount: 3, OnDeploy: common.ActionCreate}
	s := state.Project{ID: p.ID, Name: p.Name}
	s.Provider.AWS = &state.ProviderAWS{AccountID: "123456789012", Region: "us-east-2", BootstrapStackName: "original", AutomationRoleARN: "role"}
	x := &campaignChange{Project: changeProject(c.project, c.campaignDir), Bootstrap: bootstrapIdentity(s), Phase: "network edit"}
	x.Scope = changeScope(p, s, saveSetup, x)
	cp := &campaignPause{Reason: saveSetup, Change: x, Binding: activeDigest(x), At: b.Started.Add(-time.Minute)}
	r := campaignResult{Setup: "IN PROGRESS", Teardown: "NOT RUN", Builds: "NOT RUN", BuildConcurrency: c.concurrency, Commit: strings.TrimSpace(string(c.commit)), CLIHash: c.cliHash, SidecarHash: c.sidecarHash, ManifestSHA256: specs[0].ManifestSHA256, Savepoint: cp}
	for _, v := range specs {
		r.Rows = append(r.Rows, workloadResult{ID: v.Row.ID, Status: "NOT RUN"})
	}
	if err := r.save(c.campaignDir); err != nil {
		t.Fatal(err)
	}
	if _, err := c.readPause(c.campaignDir, specs, "recover"); err != nil {
		t.Fatal(err)
	}
	p.Network.Edge.Enabled = true
	p.Network.Edge.Egress.NAT.Mode = "single"
	p.Network.Edge.OnDeploy = common.ActionCreate
	if err := c.checkChange(cp, p, s); err != nil {
		t.Fatal(err)
	}
	p.Network.Foundation.ZoneCount++
	if c.checkChange(cp, p, s) == nil {
		t.Fatal("accepted new zone count")
	}
	p.Network.Foundation.ZoneCount--
	p.Network.Edge.WAF.Enabled = true
	if c.checkChange(cp, p, s) == nil {
		t.Fatal("accepted WAF")
	}
	p.Network.Edge.WAF.Enabled = false
	x.Phase = "cascade requested"
	x.Scope = changeScope(p, s, saveCleanup, x)
	cp.Reason, cp.Binding = saveCleanup, activeDigest(x)
	r.Teardown = "FAIL"
	if err := r.save(c.campaignDir); err != nil {
		t.Fatal(err)
	}
	original, _ := os.ReadFile(filepath.Join(c.campaignDir, "campaign.json"))
	if _, err := c.readPause(c.campaignDir, specs, "recover"); err == nil {
		t.Fatal("resumed testing during teardown")
	}
	if _, err := c.readPause(c.campaignDir, specs, "cleanup"); err != nil {
		t.Fatal(err)
	}
	if after, _ := os.ReadFile(filepath.Join(c.campaignDir, "campaign.json")); string(original) != string(after) {
		t.Fatal("modified original checkpoint before verification")
	}
	s.Provider.AWS.AutomationRoleARN = "other"
	if c.checkChange(cp, p, s) == nil {
		t.Fatal("accepted changed role")
	}
	s.Provider.AWS.AutomationRoleARN = ""
	s.Provider.AWS.BootstrapStackName = ""
	if !terminalShell(s) || c.checkChange(cp, p, s) != nil {
		t.Fatal("lost final inventory checkpoint")
	}
	p.Services = []plan.Service{{Component: plan.Component{ID: "srv-test1234"}}}
	if c.checkChange(cp, p, s) == nil {
		t.Fatal("accepted new service during cleanup")
	}
}

func TestCampaignRemovalScope(t *testing.T) {
	p, s := concurrentServicesFixture()
	p.Services, p.Endpoints, p.Keys = nil, nil, nil
	img := p.Images[0]
	obs := observeLiveImage(s, img.ID)
	x := &campaignChange{Image: concurrentImageIdentity{ImageID: img.ID, AMI: obs.AMI, SnapshotIDs: obs.SnapshotIDs}}
	p.Images[0].OnDeploy = common.ActionDelete
	if err := validateRemovalScope(x, p, s); err != nil {
		t.Fatal(err)
	}
	x.Image.AMI = "changed"
	if validateRemovalScope(x, p, s) == nil {
		t.Fatal("accepted a different AMI")
	}
	x.Image.AMI = obs.AMI
	p.Images[0].OnDeploy = common.ActionCreate
	if validateRemovalScope(x, p, s) == nil {
		t.Fatal("recreated deleted image")
	}
}
func TestCampaignChangeLifecycle(t *testing.T) {
	for _, hold := range []bool{false, true} {
		t.Run(fmt.Sprintf("hold=%v", hold), func(t *testing.T) {
			specs, b, c := activeFixture(t)
			c.holdActive = hold
			c.ready = nil
			c.project.ProjectID = "prj-test1234"
			c.project.Name = "qa"
			c.project.AccountID = "123456789012"
			c.project.Region = "us-east-2"
			c.repo = repository.NewWithPaths(filepath.Join(c.project.Dir, defaults.PlanFileName), filepath.Join(c.project.Dir, defaults.StateFileName))
			p := plan.Project{ID: c.project.ProjectID, Name: c.project.Name}
			p.Network.Foundation = plan.NetworkFoundation{Cidr: "10.81.0.0/16", ZoneCount: 3, OnDeploy: common.ActionCreate}
			s := state.Project{ID: p.ID, Name: p.Name}
			s.Provider.AWS = &state.ProviderAWS{AccountID: c.project.AccountID, Region: c.project.Region, BootstrapStackName: "original", AutomationRoleARN: "role"}
			p.Network.Edge.WAF.RateLimitPerFiveMin = 1000
			if err := c.repo.WritePlan(p); err != nil {
				t.Fatal(err)
			}
			if err := c.repo.WriteState(s); err != nil {
				t.Fatal(err)
			}
			var disk campaignResult
			var phases []string
			var cleanups int
			actions := campaignActions{owner: c, retain: "on-sso-expiry", checkpoint: func(context.Context, string) (*campaignPause, error) { t.Fatal("not idle"); return nil, nil }, beforeService: func(context.Context) error { return nil },
				save: func(r campaignResult) error {
					r.BuildConcurrency, r.CLIHash, r.SidecarHash = c.concurrency, c.cliHash, c.sidecarHash
					disk = r
					if r.Savepoint != nil {
						phases = append(phases, r.Savepoint.Change.Phase)
					}
					return r.save(c.campaignDir)
				},
				setup: func(context.Context) error {
					cp, err := c.newChange(saveSetup, "network edit")
					if err != nil {
						return err
					}
					if err := c.recordChange(cp, "network edit"); err != nil {
						return err
					}
					p.Network.Edge.Enabled = true
					p.Network.Edge.OnDeploy = common.ActionCreate
					p.Network.Edge.Egress.NAT.Mode = "single"
					if err := c.repo.WritePlan(p); err != nil {
						return err
					}
					cp, err = c.newChange(saveSetup, "network planned")
					if err != nil {
						return err
					}
					if err := c.recordChange(cp, "network submitted"); err != nil {
						return err
					}
					return errActiveExpired
				},
				build: func(context.Context, []workloadMatrixSpec, measureBuildPhase) error {
					t.Fatal("unexpected build")
					return nil
				},
				row: func(context.Context, workloadMatrixSpec) (string, error) {
					t.Fatal("unexpected service")
					return "", nil
				},
				teardown: func(context.Context) error {
					cleanups++
					if c.change == nil || c.change.Reason != saveCleanup {
						t.Fatal("lost deletion guard")
					}
					if err := c.recordChange(c.change, "inventory pending"); err != nil {
						return err
					}
					if cleanups == 1 {
						return fmt.Errorf("interrupted inventory")
					}
					return nil
				}}
			if err := executeCampaign(t.Context(), string(c.commit), specs, b, actions); err == nil {
				t.Fatal("lost interruption")
			}
			if !slices.Contains(phases, "network submitted") || disk.Savepoint == nil {
				t.Fatalf("missing network checkpoint %v", phases)
			}
			if hold {
				if cleanups != 0 || disk.Savepoint.Reason != saveSetup || disk.Setup != "IN PROGRESS" {
					t.Fatal("unapproved cascade after active hold")
				}
				return
			}
			if cleanups != 1 || disk.Savepoint.Reason != saveCleanup || disk.Teardown != "FAIL" {
				t.Fatal("cleanup failure lost its forward checkpoint")
			}
			c.budget.Started = disk.Savepoint.At.Add(time.Second)
			previous, err := c.readPause(c.campaignDir, specs, "cleanup")
			if err != nil {
				t.Fatal(err)
			}
			actions.cleanupOnly = true
			actions.previous = &previous
			actions.setup = func(context.Context) error { t.Fatal("recreated project"); return nil }
			if err := executeCampaign(t.Context(), string(c.commit), specs, b, actions); err != nil {
				t.Fatal(err)
			}
			if cleanups != 2 || disk.Teardown != "PASS" || disk.Savepoint != nil || disk.Setup != "BLOCKED" {
				t.Fatal("incorrect cleanup disposition")
			}
		})
	}
}

func TestCampaignServingDeploymentScope(t *testing.T) {
	p, s := concurrentServicesFixture()
	p.Services = p.Services[:1]
	id := p.Services[0].ID
	p.Services[0].OnDeploy = common.ActionUpdate
	p.Services[0].Scaling.MinInstances, p.Services[0].Scaling.MaxInstances = 2, 2
	s.Services = []state.Service{{Component: state.ComponentIDName(id, p.Services[0].Name), Status: state.ServiceStatusDeploying, AWS: &state.ServiceAWS{}}}
	svc := state.DeploymentOperation{Kind: common.ComponentKindService, ID: id, Action: "apply"}
	auth := state.DeploymentOperation{Kind: common.ComponentKindAuthManifest, ID: planner.AuthManifestsComponentID, Action: "apply"}
	bind := func(ops ...state.DeploymentOperation) (string, error) {
		s.ActiveDeployment = &state.ActiveDeployment{Scope: ops}
		return scaleBinding(liveAWSProject{}, "workspace", p, s, &campaignActive{Scale: &overlapProgress{Phase: fleetSecond}})
	}
	before, err := bind(svc)
	if err != nil {
		t.Fatal(err)
	}
	for _, scope := range [][]state.DeploymentOperation{{svc, auth}, {auth, svc}} {
		if after, err := bind(scope...); err != nil || before != after {
			t.Fatalf("expected companion changed checkpoint: %v", err)
		}
	}
	other, wrongName, wrongAction, wrongKind, del := svc, auth, auth, auth, svc
	other.ID = "srv-other123"
	wrongName.ID = "unexpected"
	wrongAction.Action = "delete"
	wrongKind.Kind = common.ComponentKindEndpoint
	del.Action = "delete"
	for _, scope := range [][]state.DeploymentOperation{nil, {auth}, {other, auth}, {svc, other}, {svc, wrongName}, {svc, wrongAction}, {svc, wrongKind}, {svc, auth, auth}, {del, auth}} {
		if _, err := bind(scope...); err == nil {
			t.Fatalf("accepted unrelated scaling scope %+v", scope)
		}
	}
	x := &campaignChange{Service: concurrentServiceIdentity{ServiceID: id}, Image: concurrentImageIdentity{ImageID: "img-test1234"}}
	reset := func(ops ...state.DeploymentOperation) error {
		return validateRemovalScope(x, plan.Project{}, state.Project{ActiveDeployment: &state.ActiveDeployment{Scope: ops}})
	}
	image := state.DeploymentOperation{Kind: common.ComponentKindImage, ID: x.Image.ImageID, Action: "delete"}
	if err := reset(del, image, auth); err != nil {
		t.Fatal(err)
	}
	if err := reset(image); err != nil {
		t.Fatal(err)
	}
	for _, scope := range [][]state.DeploymentOperation{{image, auth}, {auth}, {svc, auth}, {del, wrongName}, {del, wrongAction}} {
		if reset(scope...) == nil {
			t.Fatalf("accepted unrelated reset scope %+v", scope)
		}
	}
}

func TestCampaignScaleIntent(t *testing.T) {
	p, s := concurrentServicesFixture()
	s.Network.AWS.Foundation = state.NetworkAWSFoundation{
		Readiness:   state.NetworkFoundationReadiness{PublicRouting: state.PublicRoutingReady},
		VPC:         state.NetworkVPC{ID: "vpc-test", Status: state.ResourceNodeStatusReady},
		IGW:         state.NetworkIGW{ID: "igw-test", Status: state.ResourceNodeStatusReady},
		AZCount:     p.Network.Foundation.ZoneCount,
		Subnets:     []state.NetworkSubnet{{ID: "subnet-1", Public: true, Status: state.ResourceNodeStatusReady}, {ID: "subnet-2", Public: true, Status: state.ResourceNodeStatusReady}},
		RouteTables: []state.NetworkRouteTable{{ID: "rtb-1", Public: true, Status: state.ResourceNodeStatusReady}},
	}
	p.Services = p.Services[:1]
	p.Endpoints = nil
	p.Keys = nil
	id := p.Services[0].ID
	s.Services = []state.Service{{Component: state.ComponentIDName(id, p.Services[0].Name), Status: state.ServiceStatusActive, AWS: &state.ServiceAWS{}}}
	p.Services[0].OnDeploy = common.ActionUpdate
	p.Services[0].Scaling.MinInstances = 2
	p.Services[0].Scaling.MaxInstances = 2
	if pending, err := scaleSession(p, s, id, 2); err != nil || !pending {
		t.Fatalf("cannot continue approved edit %v", err)
	}
	p.Services[0].OnDeploy = ""
	if pending, err := scaleSession(p, s, id, 2); err != nil || pending {
		t.Fatalf("would issue completed scale again %v", err)
	}
	p.Images[0].OnDeploy = common.ActionDelete
	if _, err := scaleSession(p, s, id, 2); err == nil {
		t.Fatal("accepted unrelated deletion")
	}
}

func TestCampaignDeleteBinding(t *testing.T) {
	p, s := concurrentServicesFixture()
	s.Provider.AWS = &state.ProviderAWS{AccountID: "123456789012", Region: "us-east-2", BootstrapStackName: "original", AutomationRoleARN: "role"}
	c := &sharedWorkloadProject{}
	x := &campaignChange{Project: changeProject(c.project, c.campaignDir), Bootstrap: bootstrapIdentity(s), Components: changeComponents(p, s), Plans: componentBindings(p)}
	x.Scope = changeScope(p, s, saveCleanup, x)
	cp := &campaignPause{Change: x, Reason: saveCleanup}
	p.OnDeploy = common.ActionDelete
	p.Services[0].OnDeploy = common.ActionDelete
	p.Keys = nil
	if err := c.checkChange(cp, p, s); err != nil {
		t.Fatal(err)
	}
	p.Services[0].InstanceType = "different"
	if c.checkChange(cp, p, s) == nil {
		t.Fatal("accepted modified service with same ID")
	}
}

func TestCampaignEarlyScaleReceipt(t *testing.T) {
	const first = "i-1234567890abcdef0"
	const second = "i-1234567890abcdef1"
	c := &sharedWorkloadProject{scope: liveInventoryScope{ProjectID: "prj-test1234", Profile: "qualification-test", Region: "us-east-2"}}
	v := concurrentServiceIdentity{ServiceID: "srv-test1234"}
	v.ASGName = defaults.ServiceAWSResourceName(c.scope.ProjectID, v.ServiceID)
	c.runner = livePreflightProcessFunc(func(_ context.Context, _ string, args ...string) ([]byte, error) {
		if args[1] != "describe-auto-scaling-groups" || !slices.Contains(args, v.ASGName) {
			t.Fatal("unexpected mutation")
		}
		return json.Marshal(map[string]any{"AutoScalingGroups": []any{map[string]any{"AutoScalingGroupName": v.ASGName, "MinSize": 2, "MaxSize": 2, "DesiredCapacity": 2, "SuspendedProcesses": []any{map[string]string{"ProcessName": "AZRebalance"}}, "Instances": []any{map[string]string{"InstanceId": first, "LifecycleState": "InService", "HealthStatus": "Healthy"}, map[string]string{"InstanceId": second, "LifecycleState": "Pending"}}}}})
	})
	ctx, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()
	f, err := c.waitFleet(ctx, v, overlapProgress{Original: first, Phase: fleetUpRequest}, 2, false)
	if err != nil || f.Healthy || !slices.Equal(f.IDs, []string{first, second}) {
		t.Fatalf("lost second ID before health: %v", err)
	}
	if (overlapProgress{Original: first, Second: second, Phase: fleetHealthy}).reconcile(f) == nil {
		t.Fatal("accepted premature startup")
	}
}
