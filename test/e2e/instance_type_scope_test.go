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
	"strings"
	"testing"
)

func TestInstanceScope_ImageAddRejectsOutOfScopeShapesWithoutPlanMutation(t *testing.T) {
	for _, tc := range []struct {
		name         string
		instanceType string
		want         string
	}{
		{name: "CPU", instanceType: "c7i.large", want: "accelerator unknown"},
		{name: "AMD", instanceType: "g4ad.xlarge", want: "accelerator unknown"},
		{name: "ARM", instanceType: "g5g.xlarge", want: "architecture arm64"},
		{name: "multi GPU", instanceType: "g5.12xlarge", want: "4 image-build GPUs"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := NewTestHelper(t)
			h.InitProject("instance-scope", "us-west-2").AssertSuccess(t)
			before := h.ReadPlanFile()
			out := h.RunWithEnv(stubHFPipelineEnv(t, "text-generation"),
				"image", "add", "org/model", "--runtime", "vllm", "--instance-type", tc.instanceType, "--yes")
			out.AssertFailed(t)
			out.AssertContains(t, "uses incompatible image-build instance")
			out.AssertContains(t, tc.want)
			out.AssertContains(t, "--instance-type g5.xlarge")
			if after := h.ReadPlanFile(); after != before {
				t.Fatalf("rejected image instance mutated plan:\n%s", after)
			}
		})
	}
}

func TestInstanceScope_ServiceAddRejectsOutOfScopeShapesWithoutPlanMutation(t *testing.T) {
	for _, tc := range []struct {
		name         string
		instanceType string
		want         string
	}{
		{name: "CPU", instanceType: "c7i.large", want: "accelerator unknown"},
		{name: "AMD", instanceType: "g4ad.xlarge", want: "accelerator unknown"},
		{name: "ARM", instanceType: "g5g.xlarge", want: "architecture arm64"},
		{name: "multi GPU", instanceType: "g5.12xlarge", want: "4 service GPUs"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := NewTestHelper(t)
			h.InitProject("instance-scope", "us-west-2").AssertSuccess(t)
			h.injectImageIntoPlan(t, "img-instance1", "bundle", "")
			before := h.ReadPlanFile()
			out := h.Run("service", "add", "bundle", "--name", "api", "--instance-type", tc.instanceType, "--yes")
			out.AssertFailed(t)
			out.AssertContains(t, "uses incompatible service instance")
			out.AssertContains(t, tc.want)
			out.AssertContains(t, "--instance-type g5.xlarge")
			if after := h.ReadPlanFile(); after != before {
				t.Fatalf("rejected service instance mutated plan:\n%s", after)
			}
		})
	}
}

func TestInstanceScope_ImageAndServiceEditRejectMultiGPUWithoutPlanMutation(t *testing.T) {
	t.Run("image", func(t *testing.T) {
		h := NewTestHelper(t)
		h.InitProject("instance-scope", "us-west-2").AssertSuccess(t)
		env := stubHFPipelineEnv(t, "text-generation")
		model := h.RunWithEnv(env, "model", "add", "org/model", "--yes").AssertSuccess(t)
		modelID := h.ExtractIDWithPrefix(model.Output, "mdl")
		add := h.RunWithEnv(env,
			"image", "add", modelID, "--runtime", "vllm", "--instance-type", "g6.xlarge", "--yes").AssertSuccess(t)
		imageID := h.ExtractIDWithPrefix(add.Output, "img")
		before := h.ReadPlanFile()
		out := h.RunWithEnv(env, "image", "edit", imageID, "--instance-type", "g5.12xlarge", "--yes")
		out.AssertFailed(t)
		out.AssertContains(t, "4 image-build GPUs")
		if after := h.ReadPlanFile(); after != before {
			t.Fatalf("rejected image edit mutated plan:\n%s", after)
		}
	})

	t.Run("service", func(t *testing.T) {
		h := NewTestHelper(t)
		h.InitProject("instance-scope", "us-west-2").AssertSuccess(t)
		h.injectImageIntoPlan(t, "img-instance1", "bundle", "")
		add := h.Run("service", "add", "bundle", "--name", "api", "--instance-type", "g6.xlarge", "--yes").AssertSuccess(t)
		serviceID := h.ExtractIDWithPrefix(add.Output, "srv")
		before := h.ReadPlanFile()
		servicePlan := before
		if idx := strings.Index(before, "services:"); idx >= 0 {
			servicePlan = before[idx:]
		}
		if !strings.Contains(servicePlan, "architecture: x86_64") || !strings.Contains(servicePlan, "accelerator: nvidia") {
			t.Fatalf("service instance facts missing from plan:\n%s", before)
		}
		out := h.Run("service", "edit", serviceID, "--instance-type", "g5.12xlarge", "--yes")
		out.AssertFailed(t)
		out.AssertContains(t, "4 service GPUs")
		if after := h.ReadPlanFile(); after != before {
			t.Fatalf("rejected service edit mutated plan:\n%s", after)
		}
	})
}

func TestInstanceScope_DeployRejectsHandEditedMissingGPUSnapshot(t *testing.T) {
	h := NewTestHelper(t)
	h.InitProject("instance-scope", "us-west-2").AssertSuccess(t)
	h.injectImageIntoPlan(t, "img-instance1", "bundle", "")
	h.replacePlanText(t, `      gpu:
        instance_type: g5.xlarge
        count: 1
        memory_mib: 22888
        vcpu: 4
`, "")

	out := h.RunDeploy("--dry-run", "--yes")
	out.AssertFailed(t)
	out.AssertContains(t, "uses incompatible image-build instance")
	out.AssertContains(t, "0 image-build GPUs")
	out.AssertContains(t, "lvx image edit img-instance1 --instance-type g5.xlarge")
	out.AssertNotContains(t, "Credential Resolution")
}

func TestInstanceScope_DeployRejectsHandEditedInstanceSnapshotMismatch(t *testing.T) {
	h := NewTestHelper(t)
	h.InitProject("instance-scope", "us-west-2").AssertSuccess(t)
	h.injectImageIntoPlan(t, "img-instance1", "bundle", "")
	h.replacePlanText(t, "    instance_type: g5.xlarge\n", "    instance_type: c7i.large\n")

	out := h.RunDeploy("--dry-run", "--yes")
	out.AssertFailed(t)
	out.AssertContains(t, "0 image-build GPUs")
	out.AssertContains(t, "lvx image edit img-instance1 --instance-type g5.xlarge")
	out.AssertNotContains(t, "Launching ephemeral build worker")
}

func TestInstanceScope_ServiceTensorParallelFlagRemovedAndDefaultPersisted(t *testing.T) {
	h := NewTestHelper(t)
	h.InitProject("instance-scope", "us-west-2").AssertSuccess(t)
	h.injectImageIntoPlan(t, "img-instance1", "bundle", "")
	before := h.ReadPlanFile()

	rejected := h.Run("service", "add", "bundle", "--name", "api", "--tensor-parallel-size", "2", "--yes")
	rejected.AssertFailed(t)
	rejected.AssertContains(t, "unknown flag: --tensor-parallel-size")
	if after := h.ReadPlanFile(); after != before {
		t.Fatalf("removed tensor-parallel flag mutated plan:\n%s", after)
	}

	h.Run("service", "add", "bundle", "--name", "api", "--yes").AssertSuccess(t)
	servicePlan := h.ReadPlanFile()
	if !strings.Contains(servicePlan, "tensor_parallel_size: 1") {
		t.Fatalf("service plan does not persist the effective v0.1 value:\n%s", servicePlan)
	}
}

func TestInstanceScope_DeployRejectsHandEditedTensorParallel(t *testing.T) {
	h := NewTestHelper(t)
	h.InitProject("instance-scope", "us-west-2").AssertSuccess(t)
	h.injectImageIntoPlan(t, "img-instance1", "bundle", "")
	added := h.Run("service", "add", "bundle", "--name", "api", "--yes").AssertSuccess(t)
	serviceID := h.ExtractIDWithPrefix(added.Output, "srv")
	h.replacePlanText(t, "tensor_parallel_size: 1", "tensor_parallel_size: 4")

	out := h.RunDeploy("--dry-run", "--yes")
	out.AssertFailed(t)
	out.AssertContains(t, "tensor parallel size 4")
	out.AssertContains(t, "lvx service delete "+serviceID+" --cascade")
	out.AssertNotContains(t, "Credential Resolution")
	out.AssertNotContains(t, "Launching ephemeral build worker")
}

func TestInstanceScope_PlanAndDeployAggregateBlockersBeforeCloudWork(t *testing.T) {
	h := NewTestHelper(t)
	h.InitProject("instance-scope", "us-west-2").AssertSuccess(t)
	h.injectImageIntoPlan(t, "img-multi01", "multi", "")
	h.replacePlanText(t, "        count: 1\n", "        count: 4\n")
	h.injectImageIntoPlan(t, "img-arm0001", "arm", "")
	h.replacePlanText(t, "      architecture: x86_64\n", "      architecture: arm64\n")
	before := h.ReadPlanFile()

	planOut := h.Run("plan")
	planOut.AssertFailed(t)
	for _, want := range []string{"LVX Deploy Plan", "img-multi01", "4 image-build GPUs", "img-arm0001", "architecture arm64"} {
		planOut.AssertContains(t, want)
	}
	planOut.AssertNotContains(t, "Resolving AWS credentials")
	planOut.AssertNotContains(t, "Fetching EC2 availability")
	if got := strings.Count(planOut.Output, "uses incompatible image-build instance"); got != 2 {
		t.Fatalf("plan blocker count = %d:\n%s", got, planOut.Output)
	}
	if after := h.ReadPlanFile(); after != before {
		t.Fatalf("blocked plan mutated lvx-plan.yaml:\n%s", after)
	}

	deployOut := h.RunDeploy("--dry-run", "--yes")
	deployOut.AssertFailed(t)
	for _, want := range []string{"img-multi01", "4 image-build GPUs", "img-arm0001", "architecture arm64"} {
		deployOut.AssertContains(t, want)
	}
	deployOut.AssertNotContains(t, "Credential Resolution")
	deployOut.AssertNotContains(t, "Launching ephemeral build worker")
	if got := strings.Count(deployOut.Output, "uses incompatible image-build instance"); got != 2 {
		t.Fatalf("deploy blocker count = %d:\n%s", got, deployOut.Output)
	}
	if after := h.ReadPlanFile(); after != before {
		t.Fatalf("blocked deploy mutated lvx-plan.yaml:\n%s", after)
	}
}
