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

package plan

import (
	"strings"
	"testing"

	"lvx-deploy/internal/planner"
	"lvx-deploy/internal/types"
	"lvx-deploy/internal/types/common"
	plantypes "lvx-deploy/internal/types/plan"
)

func TestSubstepsForOperation_NetworkFoundation(t *testing.T) {
	net := &types.Network{}
	op := planner.Operation{
		Action:        common.ActionCreate,
		ComponentType: common.ComponentKindNetwork,
		ComponentID:   planner.NetworkFoundationComponentID,
		Component:     net,
	}
	substeps := SubstepsForOperation(op, SubstepsOptions{})
	if len(substeps) == 0 {
		t.Fatal("expected network foundation substeps")
	}
	if substeps[0].Key != types.StepAWSCreateVPC {
		t.Fatalf("first step = %q, want %q", substeps[0].Key, types.StepAWSCreateVPC)
	}
}

func TestSubstepsForOperation_ServiceCreate(t *testing.T) {
	op := planner.Operation{
		Action:        common.ActionCreate,
		ComponentType: common.ComponentKindService,
	}
	substeps := SubstepsForOperation(op, SubstepsOptions{})
	if len(substeps) == 0 {
		t.Fatal("expected service create substeps")
	}
	foundIAM := false
	for _, s := range substeps {
		if s.Key == types.StepAWSServiceIAMCreate {
			foundIAM = true
			break
		}
	}
	if !foundIAM {
		t.Fatal("expected IAM create step in service substeps")
	}
}

func TestSubstepsForOperation_HTTPSEndpoint(t *testing.T) {
	endpoint := types.Endpoint{}
	endpoint.Plan.Hostname = "api.example.com"
	op := planner.Operation{
		Action:        common.ActionCreate,
		ComponentType: common.ComponentKindEndpoint,
		Component:     endpoint,
	}
	substeps := SubstepsForOperation(op, SubstepsOptions{})
	joined := joinSubstepDisplays(substeps)
	for _, want := range []string{
		types.EndpointStepDisplayName[types.StepAWSEndpointCertificateRequest],
		types.EndpointStepDisplayName[types.StepAWSEndpointDNSVerify],
	} {
		if !strings.Contains(joined, want) {
			t.Fatalf("expected %q in substeps: %s", want, joined)
		}
	}
}

func TestPlanStepsForOperation_EndpointUsesFlatSubsteps(t *testing.T) {
	endpoint := types.Endpoint{}
	endpoint.Plan.Hostname = "api.example.com"
	op := planner.Operation{
		Action:        common.ActionCreate,
		ComponentType: common.ComponentKindEndpoint,
		Component:     endpoint,
	}
	got := PlanStepsForOperation(op, PlanStepsOptions{Verbose: true})
	want := SubstepsForOperation(op, SubstepsOptions{Verbose: true})
	if len(got) != len(want) {
		t.Fatalf("len(got)=%d len(want)=%d", len(got), len(want))
	}
	for i := range got {
		if got[i].Display != want[i].Display || got[i].Key != want[i].Key {
			t.Fatalf("step[%d]: got %+v want display=%q key=%q", i, got[i], want[i].Display, want[i].Key)
		}
	}
}

func TestPlanStepsForOperation_NetworkMatchesSubsteps(t *testing.T) {
	net := &types.Network{}
	op := planner.Operation{
		Action:        common.ActionCreate,
		ComponentType: common.ComponentKindNetwork,
		ComponentID:   planner.NetworkFoundationComponentID,
		Component:     net,
	}
	diff := &planner.DiffResult{
		Plan:  &types.Project{ID: "prj-test"},
		State: &types.Project{ID: "prj-test"},
	}
	substeps := SubstepsForOperation(op, SubstepsOptions{Diff: diff})
	planSteps := PlanStepsForOperation(op, PlanStepsOptions{Diff: diff, Verbose: true})
	if len(planSteps) != len(substeps) {
		t.Fatalf("len(plan)=%d len(substeps)=%d", len(planSteps), len(substeps))
	}
	for i := range substeps {
		if planSteps[i].Key != substeps[i].Key {
			t.Fatalf("step[%d] key: plan=%q substep=%q", i, planSteps[i].Key, substeps[i].Key)
		}
	}
	if planSteps[0].Key != types.StepAWSCreateVPC {
		t.Fatalf("first step = %q, want %q", planSteps[0].Key, types.StepAWSCreateVPC)
	}
}

func TestSubstepsForOperation_DockerHubUpdateIncludesPullThroughRule(t *testing.T) {
	op := planner.Operation{
		Action:        common.ActionUpdate,
		ComponentType: common.ComponentKindCredentials,
		ComponentID:   planner.DockerHubCredentialsComponentID,
	}
	got := joinSubstepDisplays(SubstepsForOperation(op, SubstepsOptions{}))
	want := "Update Docker Hub credentials in Secrets Manager\nUpdate ECR pull-through cache rule"
	if got != want {
		t.Fatalf("substeps =\n%s\nwant\n%s", got, want)
	}
}

func TestSubstepsForOperation_AuthBinariesFollowPendingImageArchitectures(t *testing.T) {
	op := planner.Operation{ComponentType: common.ComponentKindAuthBinaries}
	image := func(architecture string) plantypes.Image {
		return plantypes.Image{Resolved: &plantypes.ImageResolution{Architecture: architecture}}
	}

	for _, test := range []struct {
		name   string
		images []plantypes.Image
		want   string
	}{
		{name: "v0.1 x86 only", images: []plantypes.Image{image("x86_64"), image("amd64")}, want: "Ensure lvx-auth-amd64 is available in project storage"},
		{name: "future mixed", images: []plantypes.Image{image("aarch64"), image("x86_64")}, want: "Ensure lvx-auth-amd64 is available in project storage\nEnsure lvx-auth-arm64 is available in project storage"},
	} {
		t.Run(test.name, func(t *testing.T) {
			diff := &planner.DiffResult{Images: planner.ImageDiff{ToBuild: test.images}}
			got := joinSubstepDisplays(SubstepsForOperation(op, SubstepsOptions{Diff: diff, Verbose: true}))
			if got != test.want {
				t.Fatalf("substeps =\n%s\nwant\n%s", got, test.want)
			}
		})
	}
}

func joinSubstepDisplays(substeps []OperationSubstep) string {
	var parts []string
	for _, s := range substeps {
		parts = append(parts, s.Display)
	}
	return strings.Join(parts, "\n")
}
