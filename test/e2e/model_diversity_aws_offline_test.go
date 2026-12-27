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
	"strings"
	"testing"
	"time"

	"lvx-deploy/internal/types/common"
	plantypes "lvx-deploy/internal/types/plan"
	"lvx-deploy/internal/types/state"
)

func TestValidateModelDiversityImageScenarioAcceptsOnlyFrozenImageStage(t *testing.T) {
	planProject, stateProject := modelDiversityImageFixture()
	if _, err := validateModelDiversityImageScenario(planProject, stateProject); err != nil {
		t.Fatal(err)
	}

	tests := []struct {
		name   string
		mutate func(*plantypes.Project, *state.Project)
		want   string
	}{
		{name: "standalone model", mutate: func(p *plantypes.Project, _ *state.Project) {
			p.Models = []plantypes.Model{{Component: plantypes.Component{ID: "mdl-other123", OnDeploy: common.ActionCreate}}}
		}, want: "no standalone model"},
		{name: "prior state", mutate: func(_ *plantypes.Project, s *state.Project) { s.Images = []state.Image{{}} }, want: "fresh component state"},
		{name: "foundation missing create intent", mutate: func(p *plantypes.Project, _ *state.Project) {
			p.Network.Foundation.OnDeploy = ""
		}, want: "foundation CREATE intent"},
		{name: "edge enabled too early", mutate: func(p *plantypes.Project, _ *state.Project) {
			p.Network.Edge.Enabled = true
			p.Network.Edge.OnDeploy = common.ActionCreate
		}, want: "edge disabled"},
		{name: "floating revision", mutate: func(p *plantypes.Project, _ *state.Project) { p.Images[0].Resolved.Model.Ref = modelDiversityRepo }, want: "approved x86_64"},
		{name: "wrong pipeline", mutate: func(p *plantypes.Project, _ *state.Project) {
			p.Images[0].Resolved.Model.Source.HuggingFace.PipelineTag = "feature-extraction"
		}, want: "frozen TinyLlama metadata"},
		{name: "wrong architecture family metadata", mutate: func(p *plantypes.Project, _ *state.Project) {
			p.Images[0].Resolved.Model.Source.HuggingFace.SafetensorsParameterTotal++
		}, want: "frozen TinyLlama metadata"},
		{name: "wrong runtime", mutate: func(p *plantypes.Project, _ *state.Project) { p.Images[0].Resolved.Runtime.Digest = "sha256:different" }, want: "digest-pinned"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			candidatePlan, candidateState := modelDiversityImageFixture()
			test.mutate(&candidatePlan, &candidateState)
			_, err := validateModelDiversityImageScenario(candidatePlan, candidateState)
			if err == nil || !strings.Contains(err.Error(), test.want) {
				t.Fatalf("error = %v, want %q", err, test.want)
			}
		})
	}
}

func TestValidateModelDiversityServiceScenarioAcceptsOnlySettledPrerequisites(t *testing.T) {
	planProject, stateProject := modelDiversityServiceFixture()
	if _, err := validateModelDiversityServiceScenario(planProject, stateProject, "img-test1234"); err != nil {
		t.Fatal(err)
	}

	tests := []struct {
		name   string
		mutate func(*plantypes.Project, *state.Project)
		want   string
	}{
		{name: "wrong materialized model", mutate: func(p *plantypes.Project, _ *state.Project) { p.Models[0].ID = "mdl-other123" }, want: "materialized model"},
		{name: "image not ready", mutate: func(_ *plantypes.Project, s *state.Project) { s.Images[0].Status = state.ImageStatusBuilding }, want: "READY image"},
		{name: "edge not ready", mutate: func(_ *plantypes.Project, s *state.Project) { s.Network.Status = state.NetworkStatusFoundationReady }, want: "READY network edge"},
		{name: "two service instances", mutate: func(p *plantypes.Project, _ *state.Project) { p.Services[0].Scaling.MaxInstances = 2 }, want: "one-A10G"},
		{name: "public endpoint", mutate: func(p *plantypes.Project, _ *state.Project) { p.Endpoints[0].RequireAuth = new(false) }, want: "authenticated HTTP"},
		{name: "wrong path", mutate: func(p *plantypes.Project, _ *state.Project) { p.Endpoints[0].PathPrefix = "/" }, want: "authenticated HTTP"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			candidatePlan, candidateState := modelDiversityServiceFixture()
			test.mutate(&candidatePlan, &candidateState)
			_, err := validateModelDiversityServiceScenario(candidatePlan, candidateState, "img-test1234")
			if err == nil || !strings.Contains(err.Error(), test.want) {
				t.Fatalf("error = %v, want %q", err, test.want)
			}
		})
	}
}

func TestReviewModelDiversityStartupLogEventsRequiresSuccessAndRejectsFatalSignatures(t *testing.T) {
	events := []modelDiversityLogEvent{
		{LogStreamName: "i-test-cloud-init", Message: "LVX service boot: PyTorch CUDA preflight passed (GPU ready)"},
		{LogStreamName: "i-test-cloud-init", Message: "LVX service boot: vLLM CUDA CLI preflight passed"},
		{LogStreamName: "i-test-cloud-init", Message: "LVX service boot: inference healthy with zero Docker restarts (attempt 1)"},
		{LogStreamName: "i-test-docker", Message: "INFO resolved architecture LlamaForCausalLM"},
	}
	review := reviewModelDiversityStartupLogEvents(events)
	if !review.complete() || !review.ArchitectureSeen || review.DockerEvents != 1 || len(review.StreamNames) != 2 {
		t.Fatalf("unexpected successful review: %+v", review)
	}

	events = append(events, modelDiversityLogEvent{LogStreamName: "i-test-docker", Message: "RuntimeError: failed to load model"})
	review = reviewModelDiversityStartupLogEvents(events)
	if review.complete() || len(review.FatalCategories) != 1 || review.FatalCategories[0] != "runtime error" {
		t.Fatalf("fatal review was not classified safely: %+v", review)
	}
}

func TestQueryModelDiversityStartupLogsUsesExactBoundedGroup(t *testing.T) {
	runner := &staticLiveRunner{output: []byte(`{"events":[{"message":"LVX service boot: PyTorch CUDA preflight passed","logStreamName":"i-test-cloud-init"}]}`)}
	_, err := queryModelDiversityStartupLogs(context.Background(), runner, liveInventoryScope{
		ProjectID: "prj-test1234", Region: "us-west-2", Profile: "qualification-test",
	}, "srv-test1234", "/lvx-deploy/prj-test1234/service/srv-test1234", time.Unix(1, 0))
	if err != nil {
		t.Fatal(err)
	}
	call := strings.Join(runner.calls[0], " ")
	for _, required := range []string{
		"logs filter-log-events", "--log-group-name /lvx-deploy/prj-test1234/service/srv-test1234",
		"--start-time 1000", "--max-items 5000", "--region us-west-2", "--profile qualification-test",
	} {
		if !strings.Contains(call, required) {
			t.Fatalf("startup log call missing %q: %s", required, call)
		}
	}

	invalid := &staticLiveRunner{}
	if _, err := queryModelDiversityStartupLogs(context.Background(), invalid, liveInventoryScope{
		ProjectID: "prj-test1234", Region: "us-west-2",
	}, "srv-test1234", "/wrong/group", time.Now()); err == nil {
		t.Fatal("expected mismatched log group to fail closed")
	}
	if len(invalid.calls) != 0 {
		t.Fatalf("invalid log identity invoked AWS: %v", invalid.calls)
	}
}

type emptyModelDiversityInventoryRunner struct {
	calls int
}

func (r *emptyModelDiversityInventoryRunner) Run(_ context.Context, _ string, args ...string) ([]byte, error) {
	r.calls++
	call := strings.Join(args, " ")
	switch {
	case strings.Contains(call, "autoscaling describe-auto-scaling-groups"):
		return []byte(`{"AutoScalingGroups":[]}`), nil
	case strings.Contains(call, "elbv2 describe-target-groups"):
		return []byte(`{"TargetGroups":[]}`), nil
	case strings.Contains(call, "ec2 describe-instances"):
		return []byte(`{"Reservations":[]}`), nil
	case strings.Contains(call, "ec2 describe-images"):
		return []byte(`{"Images":[]}`), nil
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

func TestWaitForModelDiversityCloudAbsenceCombinesImageServiceAndNetworkChecks(t *testing.T) {
	runner := &emptyModelDiversityInventoryRunner{}
	err := waitForModelDiversityCloudAbsence(context.Background(), runner, liveInventoryScope{
		ProjectID: "prj-test1234", Region: "us-west-2", Profile: "qualification-test",
	}, concurrentImageIdentity{
		ImageID: "img-test1234", AMI: "ami-00000000000000001", SnapshotIDs: []string{"snap-00000000000000001"},
	}, concurrentServiceIdentity{
		ServiceID: "srv-test1234", ASGName: "lvx-test", TargetGroupARN: "arn:aws:elasticloadbalancing:us-west-2:123456789012:targetgroup/lvx-test/hash",
	})
	if err != nil {
		t.Fatal(err)
	}
	if runner.calls != 7 {
		t.Fatalf("inventory calls = %d, want ASG, target group, instance, AMI, snapshot, NAT, and tagged checks", runner.calls)
	}
}

func modelDiversityImageFixture() (plantypes.Project, state.Project) {
	enabled := true
	source := common.ModelSource{
		Type: common.ModelSourceTypeHuggingFace,
		HuggingFace: &common.ModelSourceHuggingFace{
			RepoID: modelDiversityRepo, Revision: modelDiversityRevision,
			UsedStorageBytes: 6604219014, SafetensorsParameterTotal: modelDiversityParameterCount,
			SafetensorsParametersByDtype: map[string]int64{"BF16": modelDiversityParameterCount},
			EstimatedWeightBytes:         modelDiversityWeightBytes, PipelineTag: "text-generation", LibraryName: "transformers",
		},
	}
	image := concurrentImageFixture("img-test1234", "tinyllama", "mdl-test1234", modelDiversityRuntimeDigest)
	image.Resolved.Model.Source = source
	image.Resolved.Model.Ref = modelDiversityRepo + ":" + modelDiversityRevision
	image.Resolved.Fingerprint = "sha256:tinyllama"
	return plantypes.Project{
		ID: "prj-test1234",
		Network: plantypes.Network{
			Foundation: plantypes.NetworkFoundation{Enabled: &enabled, Cidr: "10.85.0.0/16", ZoneCount: 2, OnDeploy: common.ActionCreate},
			Edge:       plantypes.NetworkEdge{Enabled: false},
		},
		Credentials: plantypes.Credentials{DockerHub: plantypes.DockerHubCredentials{Username: "qualified-user"}},
		Images:      []plantypes.Image{image},
	}, state.Project{ID: "prj-test1234"}
}

func modelDiversityServiceFixture() (plantypes.Project, state.Project) {
	project, stateProject := modelDiversityImageFixture()
	project.Images[0].OnDeploy = ""
	project.Network.Foundation.OnDeploy = ""
	project.Network.Edge = plantypes.NetworkEdge{Enabled: true}
	project.Models = []plantypes.Model{{
		Component: plantypes.Component{ID: project.Images[0].ModelID},
		Ref:       modelDiversityRepo + ":" + modelDiversityRevision,
		Resolved: &plantypes.ModelResolution{
			Source: project.Images[0].Resolved.Model.Source,
		},
	}}
	service := concurrentServiceFixture("srv-test1234", "tinyllama", project.Images[0].ID)
	endpoint := plantypes.Endpoint{
		Component: plantypes.Component{ID: "ept-test1234", Name: "tinyllama", OnDeploy: common.ActionCreate},
		ServiceID: service.ID, PathPrefix: modelDiversityPathPrefix,
	}
	key := plantypes.Key{
		Component:  plantypes.Component{ID: "key-test1234", Name: "tinyllama", OnDeploy: common.ActionCreate},
		EndpointID: endpoint.ID, RateLimitPerMin: 60,
	}
	project.Services = []plantypes.Service{service}
	project.Endpoints = []plantypes.Endpoint{endpoint}
	project.Keys = []plantypes.Key{key}
	stateProject.Network.Status = state.NetworkStatusReady
	stateProject.Models = []state.Model{{
		Component: state.Component{ID: project.Images[0].ModelID},
		Status:    state.ModelStatusReady,
		Source:    project.Images[0].Resolved.Model.Source,
	}}
	stateProject.Images = []state.Image{{
		Component: state.Component{ID: project.Images[0].ID, Name: project.Images[0].Name},
		Status:    state.ImageStatusReady,
	}}
	return project, stateProject
}
