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

package deploy

import (
	"context"
	"errors"
	"lvx-deploy/internal/deploy/deployment"
	"strings"
	"testing"
	"time"

	"lvx-deploy/internal/clioutput"
	"lvx-deploy/internal/deploy/pipeline"
	"lvx-deploy/internal/planner"
	"lvx-deploy/internal/types"
	"lvx-deploy/internal/types/common"
	"lvx-deploy/internal/types/plan"
	"lvx-deploy/internal/types/state"
)

func TestServiceConsoleLink_Rendering(t *testing.T) {
	for _, tc := range []struct {
		name, region, asg     string
		verbose, dryRun, live bool
		action                common.Action
		want                  int
	}{
		{name: "create", verbose: true, region: "us-west-2", asg: "recorded-fleet", action: common.ActionCreate, want: 1},
		{name: "update", verbose: true, region: "us-west-2", asg: "recorded-fleet", action: common.ActionUpdate, want: 1},
		{name: "resume-live", verbose: true, live: true, region: "us-west-2", asg: "recorded-fleet", want: 1},
		{name: "normal", region: "us-west-2", asg: "recorded-fleet"},
		{name: "dry-run-with-resource", verbose: true, dryRun: true, region: "us-west-2", asg: "recorded-fleet"},
		{name: "no-region", verbose: true, asg: "recorded-fleet"},
		{name: "no-resource", verbose: true, region: "us-west-2"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r, buf := testRenderer(false)
			r.WithVerbose(tc.verbose).WithAWSRegion(tc.region).WithLiveFooter(tc.live)
			r.SetDryRun(tc.dryRun)
			if tc.live {
				r.Header()
				defer r.EndFailedDeployment()
			}
			r.OnServiceDeployStart("api", "srv-1", tc.action)
			info := deployment.ServiceDeploySuccessInfo{ServiceID: "srv-1", ASGName: tc.asg}
			r.OnServiceDeploySuccess("api", info, tc.action)
			r.OnServiceDeploySuccess("api", info, tc.action)
			out := buf.String()
			if got := strings.Count(out, "Service in AWS:"); got != tc.want {
				t.Fatalf("got %d service links, want %d:\n%s", got, tc.want, out)
			}
			if tc.want > 0 {
				lines := strings.Split(out, "\n")
				for i, line := range lines {
					if strings.Contains(line, "Service in AWS:") && (i == 0 || !strings.Contains(lines[i-1], "Service api")) {
						t.Fatalf("link must immediately follow success:\n%s", out)
					}
				}
			}
		})
	}
}

func TestServiceSuccessInfo_RecordedASG(t *testing.T) {
	for _, tc := range []struct {
		resource state.AWSDeployResource
		want     string
	}{
		{resource: state.AWSDeployResource{Name: " recorded-name ", ID: "other"}, want: "recorded-name"},
		{resource: state.AWSDeployResource{ID: " recorded-id "}, want: "recorded-id"},
		{},
	} {
		srv := types.Service{ID: "srv-1", State: types.ServiceState{DeployJournal: &state.AWSDeployJournal{
			Resources: map[string]state.AWSDeployResource{types.ResourceKeyServiceASG: tc.resource},
		}}}
		info := serviceDeploySuccessInfo(srv)
		if info.ServiceID != srv.ID || info.ASGName != tc.want {
			t.Fatalf("unexpected compacted journal info: %+v, want ASG %q", info, tc.want)
		}
	}
	if got := serviceDeploySuccessInfo(types.Service{ID: "srv-1"}).ASGName; got != "" {
		t.Fatalf("missing journal must not predict an ASG: %s", got)
	}
}

func TestServiceConsoleLink_MultipleAndLateMetadata(t *testing.T) {
	r, buf := testRenderer(false)
	r.WithVerbose(true).WithAWSRegion("us-west-2")
	info := deployment.ServiceDeploySuccessInfo{ServiceID: "srv-1"}
	r.OnServiceDeploySuccess("api", info, common.ActionCreate)
	info.ASGName = "first-fleet"
	r.OnServiceDeploySuccess("api", info, common.ActionCreate)
	r.OnServiceDeploySuccess("api", info, common.ActionCreate)
	r.OnServiceDeploySuccess("other", deployment.ServiceDeploySuccessInfo{ServiceID: "srv-2", ASGName: "second-fleet"}, common.ActionUpdate)
	if strings.Count(buf.String(), "Service in AWS:") != 2 || !strings.Contains(buf.String(), "#AutoScalingGroupDetails:id=first-fleet;view=details") || !strings.Contains(buf.String(), "#AutoScalingGroupDetails:id=second-fleet;view=details") {
		t.Fatalf("each completed service must get its own link, including late metadata:\n%s", buf.String())
	}
}

func TestServiceConsoleLink_SimulatedUpdateWithExistingResource(t *testing.T) {
	r, buf := testRenderer(false)
	r.WithVerbose(true).WithAWSRegion("us-west-2").WithInteractive(false).WithLiveFooter(false)
	srv := types.Service{ID: "srv-1", Plan: types.ServiceConfig{Name: "api"}, State: types.ServiceState{DeployJournal: &state.AWSDeployJournal{
		Resources: map[string]state.AWSDeployResource{types.ResourceKeyServiceASG: {Name: "existing-fleet"}},
	}}}
	o := &Orchestrator{renderer: r, Project: &types.Project{ID: "prj-1", Services: []types.Service{srv}}, StateProject: testObserved(&types.Project{}),
		ExecutionPlan: &planner.ExecutionPlan{Diff: &planner.DiffResult{}, Operations: []planner.Operation{{Phase: pipeline.Services, Action: common.ActionUpdate, ComponentType: common.ComponentKindService, ComponentID: srv.ID, Component: srv}}},
	}
	attachTestWorkspace(o, nil)
	if err := o.SimulateDeployPlan(context.Background()); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(buf.String(), "Service api updated") || strings.Contains(buf.String(), "Service in AWS:") {
		t.Fatalf("dry-run must simulate success without a console link:\n%s", buf.String())
	}
}

type consoleServiceProvider struct {
	stubCloudProvider
	result *ServiceDeployment
	err    error
}

func (p *consoleServiceProvider) ServiceDeployer(types.Service) ServiceDeployer {
	return consoleServiceDeployer{provider: p}
}

type consoleServiceDeployer struct {
	ServiceDeployer
	provider *consoleServiceProvider
}

func (d consoleServiceDeployer) Deploy(context.Context, *NetworkDeployment) (*ServiceDeployment, error) {
	return d.provider.result, d.provider.err
}

func TestServiceConsoleLink_Finalization(t *testing.T) {
	var updateOutput string
	for _, tc := range []struct {
		name                        string
		action                      common.Action
		resume, provisionOnly, fail bool
	}{
		{name: "create", action: common.ActionCreate},
		{name: "scaling-update-no-bootstrap", action: common.ActionUpdate},
		{name: "resume-bootstrap", resume: true},
		{name: "provision-only", action: common.ActionCreate, provisionOnly: true},
		{name: "failed-provision", action: common.ActionCreate, fail: true},
		{name: "failed-bootstrap", resume: true, fail: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Chdir(t.TempDir())
			r, buf := testRenderer(false)
			r.WithVerbose(true).WithAWSRegion("us-west-2").WithLiveFooter(false)
			r.WithClock(func() time.Time { return time.Date(2026, 10, 27, 12, 0, 0, 0, time.UTC) })
			srv := types.Service{ID: "srv-1", OnDeploy: tc.action, Plan: types.ServiceConfig{Name: "api", ImageID: "img-1", InstanceType: "g5.xlarge"},
				State: types.ServiceState{Status: state.ServiceStatusActive, DeployJournal: &state.AWSDeployJournal{Resources: map[string]state.AWSDeployResource{types.ResourceKeyServiceASG: {Name: "stale-fleet"}}}},
			}
			if tc.resume {
				srv.State.Status = state.ServiceStatusDeploying
			}
			provider := &consoleServiceProvider{result: &ServiceDeployment{Resources: map[string]string{types.ResourceKeyServiceASG: "actual-fleet"}, ProvisionRequiresBootstrap: tc.provisionOnly}}
			if tc.fail {
				provider.err = errors.New("deploy failed")
			}
			o := &Orchestrator{
				Project:      &types.Project{ID: "prj-1", Services: []types.Service{srv}, Assets: types.ProjectAssets{Images: []plan.Image{{Component: plan.ComponentID("img-1"), Resolved: &plan.ImageResolution{}}}}},
				StateProject: testObserved(&types.Project{Services: []types.Service{srv}}),
				Providers:    map[common.Provider]CloudProvider{common.ProviderAWS: provider}, renderer: r, ResumeMode: tc.resume,
			}
			attachTestWorkspace(o, nil)
			o.journal = NewJournalWriter(o.StateProject)
			var err error
			if tc.resume {
				err = o.finalizeOneServiceBootstrap(context.Background(), 0, srv, false)
			} else {
				err = o.provisionService(context.Background(), 0, srv, nil, false)
			}
			if (err != nil) != tc.fail {
				t.Fatalf("err=%v, want failure=%v", err, tc.fail)
			}
			want := 1
			if tc.fail || tc.provisionOnly {
				want = 0
			}
			if got := strings.Count(buf.String(), "Service in AWS:"); got != want {
				t.Fatalf("got %d links, want %d:\n%s", got, want, buf.String())
			}
			if want > 0 && (!strings.Contains(buf.String(), "#AutoScalingGroupDetails:id=actual-fleet;view=details") || strings.Contains(buf.String(), "stale-fleet")) {
				t.Fatalf("link must use the newly persisted ASG:\n%s", buf.String())
			}
			if tc.name == "scaling-update-no-bootstrap" {
				updateOutput = buf.String()
			}
		})
	}
	clioutput.AssertGolden(t, "deploy_service_console_update", updateOutput)
}
