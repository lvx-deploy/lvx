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

	"lvx-deploy/internal/types/common"
	plantypes "lvx-deploy/internal/types/plan"
	"lvx-deploy/internal/types/state"
)

func TestValidateConcurrentImagesScenarioAcceptsOnlyFrozenTwoImageShape(t *testing.T) {
	planProject, stateProject := concurrentImagesFixture()
	scenario, err := validateConcurrentImagesScenario(planProject, stateProject)
	if err != nil {
		t.Fatal(err)
	}
	if len(scenario.Images) != 2 || scenario.Images[0].ID != "img-test1234" || scenario.Images[1].ID != "img-test5678" {
		t.Fatalf("unexpected sorted scenario: %+v", scenario.Images)
	}

	tests := []struct {
		name   string
		mutate func(*plantypes.Project, *state.Project)
		want   string
	}{
		{name: "one image", mutate: func(p *plantypes.Project, _ *state.Project) { p.Images = p.Images[:1] }, want: "exactly two"},
		{name: "service present", mutate: func(p *plantypes.Project, _ *state.Project) { p.Services = []plantypes.Service{{}} }, want: "must not include services"},
		{name: "prior image state", mutate: func(_ *plantypes.Project, s *state.Project) {
			s.Images = []state.Image{{Component: state.ComponentID("img-test1234")}}
		}, want: "fresh project"},
		{name: "missing docker username", mutate: func(p *plantypes.Project, _ *state.Project) { p.Credentials.DockerHub.Username = "" }, want: "Docker Hub username"},
		{name: "wrong instance", mutate: func(p *plantypes.Project, _ *state.Project) { p.Images[0].InstanceType = "g4dn.xlarge" }, want: "qualified"},
		{name: "wrong revision", mutate: func(p *plantypes.Project, _ *state.Project) {
			p.Images[0].Resolved.Model.Source.HuggingFace.Revision = "main"
		}, want: "immutable Qwen"},
		{name: "wrong pipeline", mutate: func(p *plantypes.Project, _ *state.Project) {
			p.Images[0].Resolved.Model.Source.HuggingFace.PipelineTag = "text-to-image"
		}, want: "text-generation"},
		{name: "different digest", mutate: func(p *plantypes.Project, _ *state.Project) { p.Images[1].Resolved.Runtime.Digest = "sha256:different" }, want: "same resolved runtime digest"},
		{name: "missing intent", mutate: func(p *plantypes.Project, _ *state.Project) { p.Images[0].OnDeploy = "" }, want: "on_deploy CREATE"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			candidatePlan, candidateState := concurrentImagesFixture()
			test.mutate(&candidatePlan, &candidateState)
			_, err := validateConcurrentImagesScenario(candidatePlan, candidateState)
			if err == nil || !strings.Contains(err.Error(), test.want) {
				t.Fatalf("error = %v, want %q", err, test.want)
			}
		})
	}
}

func TestOutputMarkerBufferClosesOnlyAfterEveryMarker(t *testing.T) {
	output := newOutputMarkerBuffer([]string{"worker alpha", "worker beta"})
	if _, err := output.Write([]byte("worker alpha\n")); err != nil {
		t.Fatal(err)
	}
	select {
	case <-output.ready:
		t.Fatal("marker buffer became ready before every marker appeared")
	default:
	}
	if _, err := output.Write([]byte("worker beta\n")); err != nil {
		t.Fatal(err)
	}
	select {
	case <-output.ready:
	default:
		t.Fatal("marker buffer did not become ready after every marker appeared")
	}
	if got := output.String(); !strings.Contains(got, "worker alpha") || !strings.Contains(got, "worker beta") {
		t.Fatalf("unexpected captured output: %q", got)
	}
}

func TestConcurrentImageIdentityChecksRequireDistinctStableResources(t *testing.T) {
	planProject, _ := concurrentImagesFixture()
	building := concurrentImagesState(planProject.Images, false)
	before, err := concurrentImageIdentities(building, planProject.Images, false)
	if err != nil {
		t.Fatal(err)
	}
	if err := validateDistinctConcurrentImageIdentities(before, false); err != nil {
		t.Fatal(err)
	}

	ready := concurrentImagesState(planProject.Images, true)
	after, err := concurrentImageIdentities(ready, planProject.Images, true)
	if err != nil {
		t.Fatal(err)
	}
	if err := validateDistinctConcurrentImageIdentities(after, true); err != nil {
		t.Fatal(err)
	}
	if err := requireStableConcurrentImageIdentities(before, after); err != nil {
		t.Fatal(err)
	}

	compacted := append([]concurrentImageIdentity(nil), after...)
	for index := range compacted {
		compacted[index].TaskID = ""
		compacted[index].WorkerInstance = ""
		compacted[index].LogGroup = ""
		compacted[index].LogStream = ""
	}
	if err := validateDistinctConcurrentImageIdentities(compacted, true); err != nil {
		t.Fatalf("READY artifacts should remain valid after provenance compaction: %v", err)
	}

	duplicateWorkers := append([]concurrentImageIdentity(nil), before...)
	duplicateWorkers[1].WorkerInstance = duplicateWorkers[0].WorkerInstance
	if err := validateDistinctConcurrentImageIdentities(duplicateWorkers, false); err == nil {
		t.Fatal("expected duplicate worker identity to fail")
	}
	after = append([]concurrentImageIdentity(nil), before...)
	after[1].TaskID = "tsk-replacement"
	if err := requireStableConcurrentImageIdentities(before, after); err == nil {
		t.Fatal("expected replacement task identity to fail")
	}
}

type concurrentImageInventoryRunner struct {
	calls []string
}

func (r *concurrentImageInventoryRunner) Run(_ context.Context, name string, args ...string) ([]byte, error) {
	call := name + " " + strings.Join(args, " ")
	r.calls = append(r.calls, call)
	switch {
	case strings.Contains(call, "describe-instances"):
		return []byte(`{"Reservations":[{"Instances":[{"InstanceId":"i-worker-a"}]}]}`), nil
	case strings.Contains(call, "describe-images"):
		return []byte(`{"Images":[{"ImageId":"ami-alpha"}]}`), nil
	case strings.Contains(call, "describe-snapshots"):
		return []byte(`{"Snapshots":[{"SnapshotId":"snap-alpha"}]}`), nil
	default:
		return nil, fmt.Errorf("unexpected process call")
	}
}

func TestQueryConcurrentImageCloudInventoryIsProjectScoped(t *testing.T) {
	runner := &concurrentImageInventoryRunner{}
	inventory, err := queryConcurrentImageCloudInventory(context.Background(), runner, liveInventoryScope{
		ProjectID: "prj-test1234",
		Region:    "us-west-2",
		Profile:   "qualification-test",
	}, []string{"snap-0abc1234"})
	if err != nil {
		t.Fatal(err)
	}
	if len(inventory.ActiveWorkers) != 1 || inventory.ActiveWorkers[0] != "i-worker-a" ||
		len(inventory.AMIs) != 1 || inventory.AMIs[0] != "ami-alpha" ||
		len(inventory.Snapshots) != 1 || inventory.Snapshots[0] != "snap-alpha" {
		t.Fatalf("unexpected inventory: %+v", inventory)
	}
	if len(runner.calls) != 3 {
		t.Fatalf("process calls = %d, want 3", len(runner.calls))
	}
	for _, call := range runner.calls {
		for _, want := range []string{"--region us-west-2", "--profile qualification-test"} {
			if !strings.Contains(call, want) {
				t.Fatalf("inventory call missing %q: %s", want, call)
			}
		}
		if strings.Contains(call, "describe-snapshots") {
			if !strings.Contains(call, "Name=snapshot-id,Values=snap-0abc1234") {
				t.Fatalf("snapshot inventory is not exact-ID scoped: %s", call)
			}
		} else if !strings.Contains(call, "Name=tag:lvx-deploy:project_id,Values=prj-test1234") {
			t.Fatalf("project inventory is not tag scoped: %s", call)
		}
	}
}

func TestQueryConcurrentImageCloudInventoryRejectsBroadScopeBeforeProcess(t *testing.T) {
	for _, scope := range []liveInventoryScope{
		{ProjectID: "*", Region: "us-west-2", Profile: "qualification-test"},
		{ProjectID: "prj-test1234", Region: "not-a-region", Profile: "qualification-test"},
		{ProjectID: "prj-test1234", Region: "us-west-2", Profile: "bad profile"},
	} {
		runner := &concurrentImageInventoryRunner{}
		if _, err := queryConcurrentImageCloudInventory(context.Background(), runner, scope, []string{"snap-0abc1234"}); err == nil {
			t.Fatalf("expected scope to fail: %+v", scope)
		}
		if len(runner.calls) != 0 {
			t.Fatalf("invalid scope invoked AWS: %v", runner.calls)
		}
	}
}

type emptyConcurrentImageInventoryRunner struct {
	calls int
}

func (r *emptyConcurrentImageInventoryRunner) Run(_ context.Context, _ string, args ...string) ([]byte, error) {
	r.calls++
	call := strings.Join(args, " ")
	switch {
	case strings.Contains(call, "describe-instances"):
		return []byte(`{"Reservations":[]}`), nil
	case strings.Contains(call, "describe-images"):
		return []byte(`{"Images":[]}`), nil
	case strings.Contains(call, "describe-snapshots"):
		return []byte(`{"Snapshots":[]}`), nil
	case strings.Contains(call, "resourcegroupstaggingapi get-resources"):
		return []byte(`{"ResourceTagMappingList":[]}`), nil
	default:
		return nil, fmt.Errorf("unexpected process call")
	}
}

func TestWaitForConcurrentImageCloudAbsenceUsesDirectAndTaggedInventories(t *testing.T) {
	runner := &emptyConcurrentImageInventoryRunner{}
	err := waitForConcurrentImageCloudAbsence(context.Background(), runner, liveInventoryScope{
		ProjectID: "prj-test1234",
		Region:    "us-west-2",
		Profile:   "qualification-test",
	}, []concurrentImageIdentity{{SnapshotIDs: []string{"snap-0abc1234"}}})
	if err != nil {
		t.Fatal(err)
	}
	if runner.calls != 4 {
		t.Fatalf("inventory calls = %d, want three direct EC2 checks and one tagged-resource check", runner.calls)
	}
}

func TestConcurrentImageTagCoveredByDirectInventory(t *testing.T) {
	for _, arn := range []string{
		"arn:aws:ec2:us-west-2:123456789012:instance/i-test",
		"arn:aws:ec2:us-west-2:123456789012:image/ami-test",
		"arn:aws:ec2:us-west-2:123456789012:snapshot/snap-test",
	} {
		if !concurrentImageTagCoveredByDirectInventory(arn) {
			t.Fatalf("expected direct inventory to cover %s", arn)
		}
	}
	if concurrentImageTagCoveredByDirectInventory("arn:aws:ec2:us-west-2:123456789012:security-group/sg-test") {
		t.Fatal("security group must remain a live tagged-resource cleanup check")
	}
}

func concurrentImagesFixture() (plantypes.Project, state.Project) {
	digest := "sha256:befccf0e7e4089aa23926bb6f887a85c0d46c2a99e6de5c5ffdf5cb7957c5b34"
	return plantypes.Project{
		ID: "prj-test1234",
		Credentials: plantypes.Credentials{DockerHub: plantypes.DockerHubCredentials{
			Username: "qualified-user",
		}},
		Images: []plantypes.Image{
			concurrentImageFixture("img-test5678", "beta", "mdl-test5678", digest),
			concurrentImageFixture("img-test1234", "alpha", "mdl-test1234", digest),
		},
	}, state.Project{ID: "prj-test1234"}
}

func concurrentImageFixture(id, name, modelID, digest string) plantypes.Image {
	return plantypes.Image{
		Component:    plantypes.Component{ID: id, Name: name, OnDeploy: common.ActionCreate},
		ModelID:      modelID,
		InstanceType: concurrentImagesInstanceType,
		Resolved: &plantypes.ImageResolution{
			Model: plantypes.ImageModelSnapshot{
				Source: common.ModelSource{
					Type: common.ModelSourceTypeHuggingFace,
					HuggingFace: &common.ModelSourceHuggingFace{
						RepoID:      concurrentImagesQwenRepo,
						Revision:    concurrentImagesQwenRevision,
						PipelineTag: "text-generation",
					},
				},
			},
			Runtime: plantypes.ImageRuntimeSnapshot{
				Type:   plantypes.RuntimeTypeVLLM,
				Tag:    concurrentImagesRuntimeTag,
				Digest: digest,
			},
			GPU: &plantypes.ImageGPU{
				InstanceType: concurrentImagesInstanceType,
				Model:        "A10G",
				Count:        1,
				MemoryMiB:    22888,
				VCPU:         4,
			},
			Architecture: "x86_64",
			Accelerator:  plantypes.ImageAcceleratorNVIDIA,
			Fingerprint:  "sha256:" + id,
		},
	}
}

func concurrentImagesState(images []plantypes.Image, ready bool) state.Project {
	project := state.Project{ID: "prj-test1234"}
	for index, image := range images {
		suffix := fmt.Sprintf("%d", index+1)
		stateImage := state.Image{
			Component: state.ComponentIDName(image.ID, image.Name),
			Status:    state.ImageStatusBuilding,
			Build: state.ImageBuild{
				Status: common.StagingTaskStatusRunning,
				TaskID: "tsk-build-" + suffix,
				Worker: &common.StagingWorkerSnapshot{
					InstanceID:    "i-worker-" + suffix,
					LogGroupName:  "/lvx/builds",
					LogStreamName: "image/" + image.ID + "/attempt-1",
				},
			},
		}
		if ready {
			stateImage.Status = state.ImageStatusReady
			stateImage.Build.Status = common.StagingTaskStatusSucceeded
			stateImage.Build.Destination.AMIID = "ami-image-" + suffix
			stateImage.Build.Destination.RootSnapshotIDs = []string{"snap-image-" + suffix}
		}
		project.Images = append(project.Images, stateImage)
	}
	return project
}
