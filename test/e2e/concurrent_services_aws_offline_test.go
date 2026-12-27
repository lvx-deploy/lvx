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
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"lvx-deploy/internal/types"
	"lvx-deploy/internal/types/common"
	plantypes "lvx-deploy/internal/types/plan"
	"lvx-deploy/internal/types/state"
)

func TestValidateConcurrentServicesScenarioAcceptsOnlyFrozenTwoBranchShape(t *testing.T) {
	planProject, stateProject := concurrentServicesFixture()
	scenario, err := validateConcurrentServicesScenario(planProject, stateProject)
	if err != nil {
		t.Fatal(err)
	}
	if len(scenario.Services) != 2 || scenario.Services[0].ID != "srv-test1234" || scenario.Services[1].ID != "srv-test5678" {
		t.Fatalf("unexpected sorted services: %+v", scenario.Services)
	}

	tests := []struct {
		name   string
		mutate func(*plantypes.Project, *state.Project)
		want   string
	}{
		{name: "two images", mutate: func(p *plantypes.Project, s *state.Project) {
			p.Images = append(p.Images, p.Images[0])
			s.Images = append(s.Images, s.Images[0])
		}, want: "exactly one"},
		{name: "image pending", mutate: func(p *plantypes.Project, _ *state.Project) { p.Images[0].OnDeploy = common.ActionUpdate }, want: "settled READY"},
		{name: "image not ready", mutate: func(_ *plantypes.Project, s *state.Project) { s.Images[0].Status = state.ImageStatusError }, want: "settled READY"},
		{name: "edge disabled", mutate: func(p *plantypes.Project, _ *state.Project) { p.Network.Edge.Enabled = false }, want: "READY network edge"},
		{name: "one service", mutate: func(p *plantypes.Project, _ *state.Project) { p.Services = p.Services[:1] }, want: "exactly two"},
		{name: "prior service state", mutate: func(_ *plantypes.Project, s *state.Project) {
			s.Services = []state.Service{{Component: state.ComponentID("srv-test1234")}}
		}, want: "fresh service"},
		{name: "wrong image", mutate: func(p *plantypes.Project, _ *state.Project) { p.Services[0].ImageID = "img-other123" }, want: "qualified"},
		{name: "wrong capacity", mutate: func(p *plantypes.Project, _ *state.Project) { p.Services[0].Scaling.MaxInstances = 2 }, want: "one-A10G"},
		{name: "public endpoint", mutate: func(p *plantypes.Project, _ *state.Project) { p.Endpoints[0].RequireAuth = new(false) }, want: "authenticated HTTP route"},
		{name: "duplicate path", mutate: func(p *plantypes.Project, _ *state.Project) { p.Endpoints[1].PathPrefix = p.Endpoints[0].PathPrefix }, want: "authenticated HTTP route"},
		{name: "key not pending", mutate: func(p *plantypes.Project, _ *state.Project) { p.Keys[0].OnDeploy = "" }, want: "must be pending"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			candidatePlan, candidateState := concurrentServicesFixture()
			test.mutate(&candidatePlan, &candidateState)
			_, err := validateConcurrentServicesScenario(candidatePlan, candidateState)
			if err == nil || !strings.Contains(err.Error(), test.want) {
				t.Fatalf("error = %v, want %q", err, test.want)
			}
		})
	}
}

func TestConcurrentServiceIdentityChecksPreserveDistinctStacksAndInstances(t *testing.T) {
	planProject, stateProject := concurrentServicesFixture()
	scenario, err := validateConcurrentServicesScenario(planProject, stateProject)
	if err != nil {
		t.Fatal(err)
	}
	detachedState := concurrentServicesState(scenario, false)
	detached, err := concurrentServiceIdentities(detachedState, scenario, false)
	if err != nil {
		t.Fatal(err)
	}
	detached[0].InstanceIDs = []string{"i-00000000000000001"}
	detached[1].InstanceIDs = []string{"i-00000000000000002"}

	activeState := concurrentServicesState(scenario, true)
	active, err := concurrentServiceIdentities(activeState, scenario, true)
	if err != nil {
		t.Fatal(err)
	}
	active[0].InstanceIDs = []string{"i-00000000000000001"}
	active[1].InstanceIDs = []string{"i-00000000000000002"}
	if err := requireStableConcurrentServiceIdentities(detached, active); err != nil {
		t.Fatal(err)
	}

	active[1].InstanceIDs = []string{"i-00000000000000003"}
	if err := requireStableConcurrentServiceIdentities(detached, active); err == nil {
		t.Fatal("expected instance replacement to fail identity stability")
	}
}

type staticLiveRunner struct {
	output []byte
	err    error
	calls  [][]string
}

func (r *staticLiveRunner) Run(_ context.Context, name string, args ...string) ([]byte, error) {
	r.calls = append(r.calls, append([]string{name}, args...))
	return append([]byte(nil), r.output...), r.err
}

func TestQueryConcurrentServiceASGInstancesRequiresExactScopedNames(t *testing.T) {
	runner := &staticLiveRunner{output: []byte(`{
  "AutoScalingGroups": [
    {"AutoScalingGroupName":"lvx-one","Instances":[{"InstanceId":"i-00000000000000001","LifecycleState":"InService"}]},
    {"AutoScalingGroupName":"lvx-two","Instances":[{"InstanceId":"i-00000000000000002","LifecycleState":"Pending"}]}
  ]
}`)}
	got, err := queryConcurrentServiceASGInstances(context.Background(), runner, liveInventoryScope{
		ProjectID: "prj-test1234",
		Region:    "us-west-2",
		Profile:   "qualification-test",
	}, []concurrentServiceIdentity{{ASGName: "lvx-one"}, {ASGName: "lvx-two"}})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(got["lvx-one"], ",") != "i-00000000000000001" || strings.Join(got["lvx-two"], ",") != "i-00000000000000002" {
		t.Fatalf("unexpected ASG inventory: %+v", got)
	}
	call := strings.Join(runner.calls[0], " ")
	for _, required := range []string{"autoscaling describe-auto-scaling-groups", "--auto-scaling-group-names lvx-one lvx-two", "--region us-west-2", "--profile qualification-test"} {
		if !strings.Contains(call, required) {
			t.Fatalf("inventory call missing %q: %s", required, call)
		}
	}

	invalid := &staticLiveRunner{}
	if _, err := queryConcurrentServiceASGInstances(context.Background(), invalid, liveInventoryScope{ProjectID: "not-a-project", Region: "us-west-2"}, []concurrentServiceIdentity{{ASGName: "lvx-one"}}); err == nil {
		t.Fatal("expected invalid project scope to fail")
	}
	if len(invalid.calls) != 0 {
		t.Fatalf("invalid scope invoked AWS: %v", invalid.calls)
	}

	emptyGroup := &staticLiveRunner{output: []byte(`{"AutoScalingGroups":[{"AutoScalingGroupName":"lvx-empty","Instances":[]}]}`)}
	empty, err := queryConcurrentServiceASGInstances(context.Background(), emptyGroup, liveInventoryScope{
		ProjectID: "prj-test1234",
		Region:    "us-west-2",
	}, []concurrentServiceIdentity{{ASGName: "lvx-empty"}})
	if err != nil {
		t.Fatal(err)
	}
	if ids, exists := empty["lvx-empty"]; !exists || len(ids) != 0 {
		t.Fatalf("zero-capacity ASG must remain distinguishable from an absent ASG: %+v", empty)
	}
}

func TestReadLiveKeySecretAndRedactionNeverExposeTokenInDiagnostics(t *testing.T) {
	token := "lvx_0123456789abcdefghijklmnopqrstuvwxyzABCDEFG"
	runner := &staticLiveRunner{output: []byte(token + "\n")}
	got, err := readLiveKeySecret(context.Background(), runner, liveInventoryScope{
		ProjectID: "prj-test1234",
		Region:    "us-west-2",
		Profile:   "qualification-test",
	}, "key-test1234", "arn:aws:secretsmanager:us-west-2:123456789012:secret:lvx-deploy/prj-test1234/keys/key-test1234-AbCdEf")
	if err != nil {
		t.Fatal(err)
	}
	if got != token {
		t.Fatal("secret reader did not return the exact private token")
	}
	redacted := redactLiveAPIKeys("Bearer " + token + " curl -H token=" + token)
	if strings.Contains(redacted, token) || strings.Count(redacted, "<redacted-api-key>") != 2 {
		t.Fatalf("token was not fully redacted: %q", redacted)
	}
}

type concurrentServiceHTTPDoer struct {
	requests int
}

func (d *concurrentServiceHTTPDoer) Do(request *http.Request) (*http.Response, error) {
	d.requests++
	if request.Header.Get("Authorization") != "Bearer lvx_0123456789abcdefghijklmnopqrstuvwxyzABCDEFG" {
		return nil, fmt.Errorf("missing private authorization")
	}
	var body string
	switch request.URL.Path {
	case "/branch-a/v1/models":
		body = `{"object":"list","data":[{"id":"/opt/lvx/model"}]}`
	case "/branch-a/v1/chat/completions":
		body = `{"id":"chatcmpl-test","choices":[{"index":0,"message":{"role":"assistant","content":"ok"}}]}`
	default:
		return nil, fmt.Errorf("unexpected route %s", request.URL.Path)
	}
	return &http.Response{
		StatusCode: http.StatusOK,
		Header:     http.Header{"Content-Type": []string{"application/json"}},
		Body:       io.NopCloser(strings.NewReader(body)),
	}, nil
}

func TestAssertConcurrentServiceAPIRecordsShapesNotBodies(t *testing.T) {
	client := &concurrentServiceHTTPDoer{}
	modelID, models, chat, err := assertConcurrentServiceAPI(
		context.Background(),
		client,
		"http://example.com/branch-a",
		"lvx_0123456789abcdefghijklmnopqrstuvwxyzABCDEFG",
	)
	if err != nil {
		t.Fatal(err)
	}
	if modelID != "/opt/lvx/model" || models.Route != "/branch-a/v1/models" || chat.Route != "/branch-a/v1/chat/completions" ||
		models.StatusCode != http.StatusOK || chat.StatusCode != http.StatusOK || client.requests != 2 {
		t.Fatalf("unexpected sanitized API evidence: model=%q models=%+v chat=%+v requests=%d", modelID, models, chat, client.requests)
	}
	if strings.Contains(models.Shape+chat.Shape, "assistant") || strings.Contains(models.Shape+chat.Shape, "content") {
		t.Fatalf("response content leaked into evidence shape: models=%q chat=%q", models.Shape, chat.Shape)
	}
}

func TestConcurrentServiceTagCoverageLeavesNonInstanceResourcesForTaggedCheck(t *testing.T) {
	for _, arn := range []string{
		"arn:aws:ec2:us-west-2:123456789012:instance/i-test",
		"arn:aws:autoscaling:us-west-2:123456789012:autoScalingGroup:uuid:autoScalingGroupName/lvx-test",
		"arn:aws:elasticloadbalancing:us-west-2:123456789012:targetgroup/lvx-test/hash",
		"arn:aws:ec2:us-west-2:123456789012:snapshot/snap-test",
		"arn:aws:ec2:us-west-2:123456789012:natgateway/nat-test",
	} {
		if !concurrentServiceTagCoveredByDirectInventory(arn) {
			t.Fatalf("expected direct inventory coverage for %s", arn)
		}
	}
	if concurrentServiceTagCoveredByDirectInventory("arn:aws:iam::123456789012:role/lvx-test") {
		t.Fatal("IAM must remain covered by project-tag inventory")
	}
}

type emptyConcurrentServiceInventoryRunner struct {
	calls int
}

func (r *emptyConcurrentServiceInventoryRunner) Run(_ context.Context, _ string, args ...string) ([]byte, error) {
	r.calls++
	call := strings.Join(args, " ")
	switch {
	case strings.Contains(call, "autoscaling describe-auto-scaling-groups"):
		return []byte(`{"AutoScalingGroups":[]}`), nil
	case strings.Contains(call, "elbv2 describe-target-groups"):
		return []byte(`{"TargetGroups":[]}`), nil
	case strings.Contains(call, "ec2 describe-instances"):
		return []byte(`{"Reservations":[]}`), nil
	case strings.Contains(call, "ec2 describe-snapshots"):
		return []byte(`{"Snapshots":[]}`), nil
	case strings.Contains(call, "ec2 describe-nat-gateways"):
		return []byte(`{"NatGateways":[]}`), nil
	case strings.Contains(call, "resourcegroupstaggingapi get-resources"):
		return []byte(`{"ResourceTagMappingList":[]}`), nil
	default:
		return nil, fmt.Errorf("unexpected inventory call: %s", call)
	}
}

func TestWaitForConcurrentServiceCloudAbsenceUsesExactAndTaggedInventories(t *testing.T) {
	runner := &emptyConcurrentServiceInventoryRunner{}
	err := waitForConcurrentServiceCloudAbsence(context.Background(), runner, liveInventoryScope{
		ProjectID: "prj-test1234",
		Region:    "us-west-2",
		Profile:   "qualification-test",
	}, []concurrentServiceIdentity{{
		ASGName:        "lvx-one",
		TargetGroupARN: "arn:aws:elasticloadbalancing:us-west-2:123456789012:targetgroup/lvx-one/hash",
	}})
	if err != nil {
		t.Fatal(err)
	}
	if runner.calls != 6 {
		t.Fatalf("inventory calls = %d, want ASG, target group, active instance, snapshot, NAT gateway, and tagged-resource checks", runner.calls)
	}
}

func TestWaitForConcurrentServiceCloudAbsenceUsesFreshFinalProbeAfterDeadline(t *testing.T) {
	runner := &emptyConcurrentServiceInventoryRunner{}
	ctx, cancel := context.WithDeadline(context.Background(), time.Now().Add(-time.Second))
	defer cancel()
	err := waitForConcurrentServiceCloudAbsence(ctx, runner, liveInventoryScope{
		ProjectID: "prj-test1234",
		Region:    "us-west-2",
		Profile:   "qualification-test",
	}, []concurrentServiceIdentity{{
		ASGName:        "lvx-one",
		TargetGroupARN: "arn:aws:elasticloadbalancing:us-west-2:123456789012:targetgroup/lvx-one/hash",
	}})
	if err != nil {
		t.Fatal(err)
	}
	if runner.calls != 6 {
		t.Fatalf("final inventory calls = %d, want 6", runner.calls)
	}
}

func TestConcurrentServiceProjectInfrastructureInventoryTreatsDeletedNATAndMissingSnapshotsAsAbsent(t *testing.T) {
	runner := &projectInfrastructureInventoryRunner{}
	scope := liveInventoryScope{ProjectID: "prj-test1234", Region: "us-west-2", Profile: "qualification-test"}
	snapshots, err := queryConcurrentServiceProjectSnapshots(context.Background(), runner, scope)
	if err != nil {
		t.Fatal(err)
	}
	nats, err := queryConcurrentServiceProjectNATGateways(context.Background(), runner, scope)
	if err != nil {
		t.Fatal(err)
	}
	if snapshots != 0 || nats != 0 {
		t.Fatalf("remaining snapshots=%d NAT gateways=%d, want zero", snapshots, nats)
	}
	for _, call := range runner.calls {
		if !strings.Contains(call, "Name=tag:lvx-deploy:project_id,Values=prj-test1234") {
			t.Fatalf("project infrastructure call was not scoped by current tag key: %s", call)
		}
	}
}

func TestConcurrentServiceActiveInstanceInventoryUsesCurrentProjectTag(t *testing.T) {
	runner := &staticLiveRunner{output: []byte(`{"Reservations":[]}`)}
	count, err := queryConcurrentServiceActiveProjectInstances(context.Background(), runner, liveInventoryScope{
		ProjectID: "prj-test1234",
		Region:    "us-west-2",
		Profile:   "qualification-test",
	})
	if err != nil {
		t.Fatal(err)
	}
	if count != 0 {
		t.Fatalf("active instance count = %d, want 0", count)
	}
	call := strings.Join(runner.calls[0], " ")
	if !strings.Contains(call, "Name=tag:lvx-deploy:project_id,Values=prj-test1234") {
		t.Fatalf("active instance call used the wrong project tag key: %s", call)
	}
}

type projectInfrastructureInventoryRunner struct {
	calls []string
}

func (r *projectInfrastructureInventoryRunner) Run(_ context.Context, _ string, args ...string) ([]byte, error) {
	call := strings.Join(args, " ")
	r.calls = append(r.calls, call)
	switch {
	case strings.Contains(call, "describe-snapshots"):
		return []byte(`{"Snapshots":[]}`), nil
	case strings.Contains(call, "describe-nat-gateways"):
		return []byte(`{"NatGateways":[{"NatGatewayId":"nat-0123456789abcdef0","State":"deleted"}]}`), nil
	default:
		return nil, fmt.Errorf("unexpected inventory call: %s", call)
	}
}

func concurrentServicesFixture() (plantypes.Project, state.Project) {
	enabled := true
	image := concurrentImageFixture("img-test1234", "qualified", "mdl-test1234", "sha256:befccf0e7e4089aa23926bb6f887a85c0d46c2a99e6de5c5ffdf5cb7957c5b34")
	image.OnDeploy = ""
	services := []plantypes.Service{
		concurrentServiceFixture("srv-test5678", "service-b", image.ID),
		concurrentServiceFixture("srv-test1234", "service-a", image.ID),
	}
	endpoints := []plantypes.Endpoint{
		{Component: plantypes.Component{ID: "ept-test5678", Name: "endpoint-b", OnDeploy: common.ActionCreate}, ServiceID: "srv-test5678", PathPrefix: "/branch-b"},
		{Component: plantypes.Component{ID: "ept-test1234", Name: "endpoint-a", OnDeploy: common.ActionCreate}, ServiceID: "srv-test1234", PathPrefix: "/branch-a"},
	}
	keys := []plantypes.Key{
		{Component: plantypes.Component{ID: "key-test5678", Name: "key-b", OnDeploy: common.ActionCreate}, EndpointID: "ept-test5678", RateLimitPerMin: 60},
		{Component: plantypes.Component{ID: "key-test1234", Name: "key-a", OnDeploy: common.ActionCreate}, EndpointID: "ept-test1234", RateLimitPerMin: 60},
	}
	planProject := plantypes.Project{
		ID: "prj-test1234",
		Network: plantypes.Network{
			Foundation: plantypes.NetworkFoundation{Enabled: &enabled, Cidr: "10.81.0.0/16", ZoneCount: 2},
			Edge:       plantypes.NetworkEdge{Enabled: true},
		},
		Images:    []plantypes.Image{image},
		Services:  services,
		Endpoints: endpoints,
		Keys:      keys,
	}
	stateProject := state.Project{
		ID: "prj-test1234",
		Network: state.Network{
			Status: state.NetworkStatusReady,
			AWS: &state.NetworkAWS{Edge: state.NetworkAWSEdge{LoadBalancer: &state.NetworkLoadBalancer{
				ARN: "arn:aws:elasticloadbalancing:us-west-2:123456789012:loadbalancer/app/lvx/hash",
			}}},
		},
		Images: []state.Image{{
			Component: state.ComponentIDName(image.ID, image.Name),
			Status:    state.ImageStatusReady,
			Build: state.ImageBuild{Status: common.StagingTaskStatusSucceeded, Destination: state.ImageDestination{
				AMIID:       "ami-00000000000000001",
				Fingerprint: image.Resolved.Fingerprint,
			}},
		}},
	}
	return planProject, stateProject
}

func concurrentServiceFixture(id, name, imageID string) plantypes.Service {
	return plantypes.Service{
		Component:          plantypes.Component{ID: id, Name: name, OnDeploy: common.ActionCreate},
		ImageID:            imageID,
		InstanceType:       concurrentImagesInstanceType,
		GPU:                &plantypes.ImageGPU{InstanceType: concurrentImagesInstanceType, Model: "A10G", Count: 1, MemoryMiB: 22888, VCPU: 4},
		Architecture:       "x86_64",
		Accelerator:        plantypes.ImageAcceleratorNVIDIA,
		TensorParallelSize: 1,
		Scaling:            plantypes.ServiceScaling{MinInstances: 1, MaxInstances: 1, ConcurrencyTarget: 2.0},
	}
}

func concurrentServicesState(scenario concurrentServicesScenario, active bool) state.Project {
	project := state.Project{ID: "prj-test1234"}
	for index, service := range scenario.Services {
		suffix := fmt.Sprintf("%d", index+1)
		status := state.ServiceStatusDeploying
		if active {
			status = state.ServiceStatusActive
		}
		project.Services = append(project.Services, state.Service{
			Component: state.ComponentIDName(service.ID, service.Name),
			Status:    status,
			AWS: &state.ServiceAWS{DeployJournal: &state.AWSDeployJournal{
				Status: state.StatusRunning,
				Resources: map[string]state.AWSDeployResource{
					types.ResourceKeyServiceASG:      {Name: "lvx-service-" + suffix},
					types.ResourceKeyServiceTG:       {ARN: "arn:aws:elasticloadbalancing:us-west-2:123456789012:targetgroup/lvx-service-" + suffix + "/hash"},
					types.ResourceKeyServiceLogGroup: {Name: "/lvx-deploy/prj-test1234/service/" + service.ID},
				},
			}},
		})
		if active {
			endpointPlan := scenario.Endpoints[service.ID]
			keyPlan := scenario.Keys[endpointPlan.ID]
			targetGroupARN := "arn:aws:elasticloadbalancing:us-west-2:123456789012:targetgroup/lvx-service-" + suffix + "/hash"
			project.Endpoints = append(project.Endpoints, state.Endpoint{
				Component: state.ComponentIDName(endpointPlan.ID, endpointPlan.Name),
				Status:    state.EndpointStatusActive,
				AWS:       &state.EndpointAWS{URL: "http://example.com" + endpointPlan.PathPrefix, TargetGroupARN: targetGroupARN},
			})
			project.Keys = append(project.Keys, state.Key{
				Component: state.ComponentIDName(keyPlan.ID, keyPlan.Name),
				Status:    state.KeyStatusActive,
				AWS:       &state.KeyAWS{SecretARN: "arn:aws:secretsmanager:us-west-2:123456789012:secret:" + keyPlan.ID},
			})
		}
	}
	return project
}
