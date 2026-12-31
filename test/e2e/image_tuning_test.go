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
	"bytes"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"

	"lvx-deploy/internal/catalog"
	"lvx-deploy/internal/defaults"
	"lvx-deploy/internal/inferencefix"
	"lvx-deploy/internal/inferencepolicy"
	"lvx-deploy/internal/repository"
	"lvx-deploy/internal/types/common"
	"lvx-deploy/internal/types/plan"
	"lvx-deploy/internal/types/state"
)

func TestImageDiagnosisAndUnclassifiedContribution(t *testing.T) {
	h := NewTestHelper(t)
	testHome := t.TempDir()
	t.Setenv("HOME", testHome)
	run := func(args ...string) *CmdResult {
		return h.RunWithEnv([]string{"AWS_CONFIG_FILE=/nonexistent", "AWS_SHARED_CREDENTIALS_FILE=/nonexistent", "AWS_EC2_METADATA_DISABLED=true", "CI=1"}, args...)
	}
	h.InitProject("image-diagnosis", "us-west-2").AssertSuccess(t)
	run("image", "diagnose", "trial").AssertFailed(t).AssertContains(t, "No recorded image build")
	resolveEnv := stubHFPipelineEnv(t, "text-generation")
	h.RunWithEnv(resolveEnv, "image", "add", "private-org/sensitive", "--name", "trial",
		"--instance-type", "g6.xlarge", "--runtime", "vllm@v0.34.0", "--yes").AssertSuccess(t)
	planPath, statePath := filepath.Join(h.tempDir, defaults.PlanFileName), filepath.Join(h.tempDir, defaults.StateFileName)
	repo := repository.NewWithPaths(planPath, statePath)
	desired, err := repo.ReadPlan()
	if err != nil {
		t.Fatal(err)
	}
	img := desired.Images[0]
	img.ID = "img-trial001"
	desired.Images[0] = img
	writePlan := func() {
		t.Helper()
		if err := repo.WritePlan(desired); err != nil {
			t.Fatal(err)
		}
	}
	writePlan()
	failure := &common.StagingError{Code: "image_build.container_exited", Message: "secret-marker\nCloudWatch logs: https://example.org/private", Diagnostics: []string{"secret-marker"}}
	si := state.Image{Component: state.ComponentIDName(img.ID, img.Name), ModelID: img.ModelID, Status: state.ImageStatusError, InstanceType: img.InstanceType,
		Build: state.ImageBuild{Status: common.StagingTaskStatusFailed, Inputs: inferencefix.Inputs(img, 1), TaskID: "tsk-trial001", Error: failure,
			Destination: state.ImageDestination{Fingerprint: img.Resolved.Fingerprint}}}
	observed := state.Project{ID: desired.ID, Images: []state.Image{si}}
	writeState := func() {
		t.Helper()
		if err := repo.WriteState(observed); err != nil {
			t.Fatal(err)
		}
	}
	writeState()
	stateBytes, err := os.ReadFile(statePath)
	if err != nil {
		t.Fatal(err)
	}
	planBytes := h.ReadPlanFile()
	assertPrivate := func(result *CmdResult) {
		t.Helper()
		for _, forbidden := range []string{"secret-marker", "example.org", "private-org", img.Resolved.Model.Source.HFRevision(),
			img.Resolved.Runtime.Digest, img.ModelID, img.ID, desired.ID, "ami-private", "[y/N]", "\x1b"} {
			result.AssertNotContains(t, forbidden)
		}
	}
	for _, ref := range []string{img.ID, img.Name, "img-trial"} {
		assertPrivate(run("image", "diagnose", ref).AssertSuccess(t).AssertContains(t, "Runtime              vLLM v0.34.0").
			AssertContains(t, "native vllm serve syntax").AssertNotContains(t, "--runtime-arg"))
	}
	_, release, err := repository.BeginMutation(t.Context(), repo)
	if err != nil {
		t.Fatal(err)
	}
	func() {
		defer func() {
			if err := release(); err != nil {
				t.Error(err)
			}
		}()
		run("image", "diagnose", "trial").AssertSuccess(t)
	}()
	run("image", "diagnose").AssertFailed(t)
	run("image", "diagnose", "trial", "extra").AssertFailed(t)
	run("image", "--help").AssertSuccess(t).AssertNotContains(t, "image contribute")
	after, err := os.ReadFile(statePath)
	if err != nil || !bytes.Equal(after, stateBytes) || h.ReadPlanFile() != planBytes {
		t.Fatalf("read-only command changed project files: %v", err)
	}
	backup := filepath.Join(h.tempDir, "plan.backup")
	if err := os.Rename(planPath, backup); err != nil {
		t.Fatal(err)
	}
	assertPrivate(run("image", "diagnose", img.Name).AssertSuccess(t).AssertContains(t, "Runtime              Unknown"))
	if err := os.Rename(backup, planPath); err != nil {
		t.Fatal(err)
	}
	ambiguous := si
	ambiguous.ID, ambiguous.Name = "img-trial002", "trial-other"
	observed.Images = append(observed.Images, ambiguous)
	writeState()
	run("image", "diagnose", "img-trial").AssertFailed(t).AssertContains(t, "ambiguous image reference")
	observed.Images = []state.Image{si}
	observed.ID = "prj-other001"
	writeState()
	run("image", "diagnose", img.ID).AssertFailed(t).AssertContains(t, "project IDs differ")
	observed.ID = "bad"
	writeState()
	run("image", "diagnose", img.ID).AssertFailed(t).AssertContains(t, "invalid project ID")
	observed.ID = desired.ID

	task := &common.StagingTask{ID: si.Build.TaskID, ImageID: si.ID, ModelID: si.ModelID, Attempt: 1, Status: common.StagingTaskStatusFailed, Error: failure,
		Destination: common.StagingTaskDestination{AMI: &common.StagingDestinationAMI{Fingerprint: img.Resolved.Fingerprint, InstanceType: img.InstanceType}}}
	recovery := inferencefix.FailedAttempt(si, task)
	if recovery == nil {
		t.Fatal("failed attempt did not preserve the startup symptom")
	}
	img.Inference.RuntimeArgs = map[string]string{"gpu-memory-utilization": "0.85"}
	img.Resolved.Inference, img.Resolved.Fingerprint = img.Inference, "private-updated"
	desired.Images[0] = img
	writePlan()
	beforeRetry := si
	si.Status, si.Build.Status, si.Build.Error = state.ImageStatusReady, common.StagingTaskStatusSucceeded, nil
	si.Build.Inputs, si.Build.Recovery = inferencefix.Inputs(img, 2), recovery
	si.Build.Destination.Fingerprint, si.Build.Destination.AMIID = img.Resolved.Fingerprint, "ami-private"
	observed.Images[0] = si
	writeState()
	run("image", "diagnose", "trial").AssertFailed(t).AssertContains(t, "no recorded failed build")
	inferencefix.Observe(t.Context(), repo, []state.Image{beforeRetry}, false)()
	fixes, err := inferencefix.List()
	if err != nil || len(fixes) != 1 || !fixes[0].Unclassified() {
		t.Fatalf("unrecognized recovery missing: %v %v", fixes, err)
	}
	fixID := fixes[0].ID()
	outside := NewTestHelper(t)
	assertPrivate(outside.Run("ic", "contribute", fixID).AssertSuccess(t).
		AssertContains(t, "--runtime-arg gpu-memory-utilization=[add sanitized value]").AssertNotContains(t, "0.85").
		AssertContains(t, "Service startup and requests are unverified."))
	run("ic", "list").AssertSuccess(t).AssertContains(t, "Local").AssertContains(t, fixID)
	h.RunWithEnv(resolveEnv, "image", "add", "private-org/sensitive", "--name", "fresh",
		"--instance-type", img.InstanceType, "--runtime", "vllm@v0.34.0", "--yes").AssertSuccess(t).AssertContains(t, "The cause is unconfirmed").AssertNotContains(t, "Applied configuration fixes")
	fresh, err := repo.ReadPlan()
	if err != nil || len(fresh.Images) != 2 || fresh.Images[1].Inference.RuntimeArgs["gpu-memory-utilization"] != "" {
		t.Fatalf("unclassified retry affected fresh image settings: %v", err)
	}
	if err := os.Rename(statePath, statePath+".backup"); err != nil {
		t.Fatal(err)
	}
	outside.Run("ic", "contribute", fixID).AssertSuccess(t)
	outside.Run("ic", "remove", fixID).AssertSuccess(t)
	outside.Run("ic", "contribute", fixID).AssertFailed(t)
}

func TestImageTuningRetrySaveAndReuse(t *testing.T) {
	h := NewTestHelper(t)
	h.InitProject("image-tuning", "us-west-2").AssertSuccess(t)
	t.Setenv("HOME", t.TempDir())
	env := stubHFPipelineEnv(t, "text-generation")
	read := func() plan.Project {
		var p plan.Project
		if err := yaml.Unmarshal([]byte(h.ReadPlanFile()), &p); err != nil {
			t.Fatal(err)
		}
		return p
	}
	run := func(args ...string) *CmdResult { return h.RunWithEnv(env, append([]string{"image"}, args...)...) }
	for _, args := range [][]string{{"--runtime-arg", "port=0"}, {"--runtime-arg", "--bad"}, {"--runtime-arg", "switch", "--remove-runtime-arg", "switch"}, {"--max-model-len", "8192"}, {"--gpu-memory-utilization", "0.8"}, {"--max-num-seqs", "64"}} {
		run(append([]string{"add", "private-org/model", "--yes"}, args...)...).AssertFailed(t)
	}
	run("add", "private-org/model", "--name", "trial", "--runtime-arg", "max-model-len=8192", "--runtime-arg", "gpu-memory-utilization=0.90", "--yes").AssertSuccess(t)
	first := read().Images[0]
	p := read()
	si := state.Image{Component: state.ComponentID(first.ID), ModelID: first.ModelID, InstanceType: first.InstanceType, Status: state.ImageStatusError, Build: state.ImageBuild{Status: common.StagingTaskStatusFailed, Destination: state.ImageDestination{Fingerprint: first.Resolved.Fingerprint}}}
	persist := func() {
		body, err := yaml.Marshal(state.Project{ID: p.ID, Images: []state.Image{si}})
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(h.tempDir, defaults.StateFileName), body, 0600); err != nil {
			t.Fatal(err)
		}
	}
	persist()

	run("edit", "trial", "--runtime-arg", "max-num-seqs=64").AssertSuccess(t)
	tuned := read().Images[0]
	if tuned.Inference.RuntimeArgs["gpu-memory-utilization"] != "0.90" || tuned.Inference.RuntimeArgs["max-model-len"] != "8192" || tuned.Resolved.Inference.RuntimeArgs["max-num-seqs"] != "64" || tuned.Resolved.Fingerprint == first.Resolved.Fingerprint {
		t.Fatal("failed image retry did not pin new settings")
	}
	si.Build.Destination.AMIID = "ami-private"
	persist()
	run("edit", "trial", "--runtime-arg", "max-num-seqs=32").AssertFailed(t)
	si.Status = state.ImageStatusReady
	si.Build.Status = common.StagingTaskStatusSucceeded
	persist()

	// Simulate the worker checkpoints for a failed build followed by a detached
	// retry. The CLI must reuse only the one changed setting, across projects.
	repo := repository.NewWithPaths(filepath.Join(h.tempDir, defaults.PlanFileName), filepath.Join(h.tempDir, defaults.StateFileName))
	// A manually tuned first success cannot create the personal catalog.
	si.Build.Inputs = inferencefix.Inputs(tuned, 1)
	si.Build.Destination.Fingerprint = tuned.Resolved.Fingerprint
	persist()
	original := si
	original.Status = state.ImageStatusBuilding
	inferencefix.Observe(t.Context(), repo, []state.Image{original}, false)()
	if _, err := os.Stat(filepath.Join(os.Getenv("HOME"), ".lvx-deploy", "inference-configs.yaml")); !os.IsNotExist(err) {
		t.Fatal("ordinary success wrote a catalog")
	}
	si.Build.Inputs = inferencefix.Inputs(tuned, 2)
	si.Build.Recovery = &state.ImageBuildRecovery{Failure: inferencepolicy.MambaCache, Previous: *inferencefix.Inputs(first, 1)}
	running := si
	running.Status = state.ImageStatusBuilding
	observe := inferencefix.Observe(t.Context(), repo, []state.Image{running}, false)
	si.Build.Destination.Fingerprint = tuned.Resolved.Fingerprint
	persist()
	observe()
	fixes, err := inferencefix.List()
	if err != nil || len(fixes) != 1 {
		t.Fatalf("local recovery missing: %+v %v", fixes, err)
	}
	id := fixes[0].ID()
	run("edit", "trial", "--runtime-arg", "max-num-seqs=32").AssertFailed(t)
	outside := NewTestHelper(t)
	outside.Run("inference-config", "list").AssertSuccess(t).AssertContains(t, id).AssertContains(t, "Local").AssertContains(t, "Community")
	shown := outside.Run("ic", "show", id).AssertSuccess(t)
	assertInferenceYAML(t, shown.Output, fixes[0])
	before := h.ReadPlanFile()
	preview := outside.Run("ic", "contribute", id).AssertSuccess(t)
	preview.AssertContains(t, "Community catalog").
		AssertContains(t, "https://github.com/lvx-deploy/lvx/issues/new?template=inference_configuration.md").
		AssertContains(t, "max-num-seqs=[add sanitized value]").
		AssertContains(t, "Nothing was sent.")
	for _, s := range []string{"private-org", first.ID, first.Resolved.Model.Source.HFRevision(), "ami-private", p.ID} {
		if strings.Contains(preview.Output, s) {
			t.Fatalf("draft leaked %q", s)
		}
	}
	if before != h.ReadPlanFile() {
		t.Fatal("preview wrote to plan")
	}
	h = NewTestHelper(t)
	h.InitProject("second-project", "us-west-2").AssertSuccess(t)
	run("add", "private-org/model", "--name", "copy", "--yes").AssertSuccess(t).
		AssertContains(t, "Local catalog").AssertContains(t, "--runtime-arg max-num-seqs=64").AssertNotContains(t, "Applied configuration fixes")
	if len(read().Images[0].Inference.RuntimeArgs) != 0 {
		t.Fatal("unreviewed local fix applied automatically")
	}
	run("edit", "copy", "--runtime-arg", "max-num-seqs=64").AssertSuccess(t)
	run("edit", "copy", "--remove-runtime-arg", "max-num-seqs", "--remove-runtime-arg", "gpu-memory-utilization").AssertSuccess(t)
	run("edit", "copy", "--runtime-arg", "max-model-len=2048").AssertSuccess(t).AssertNotContains(t, "Applied configuration fixes")
	if reset := read().Images[0]; reset.Resolved.Inference.RuntimeArgs["max-num-seqs"] != "" || reset.Inference.RuntimeArgs["gpu-memory-utilization"] != "" || reset.Inference.RuntimeArgs["max-model-len"] != "2048" {
		t.Fatal("edit reapplied saved settings")
	}
	run("add", "private-org/model", "--name", "other", "--instance-type", "g6.xlarge", "--yes").AssertSuccess(t).
		AssertContains(t, "Related fix").AssertContains(t, first.InstanceType).AssertContains(t, "--runtime-arg max-num-seqs=64").
		AssertContains(t, "Your build uses g6.xlarge").AssertNotContains(t, "Applied configuration fixes")
	if len(read().Images[1].Inference.RuntimeArgs) != 0 {
		t.Fatal("saved settings leaked to a different instance")
	}
	partial := run("add", "private-org/model", "--name", "partial", "--runtime-arg", "max-num-seqs=32", "--remove-runtime-arg", "max-model-len", "--yes").AssertSuccess(t)
	partial.AssertNotContains(t, "Applied configuration fixes")
	partial.AssertNotContains(t, "--runtime-arg max-num-seqs=64")
	if got := read().Images[2].Inference; !maps.Equal(got.RuntimeArgs, map[string]string{"max-num-seqs": "32"}) {
		t.Fatalf("partial override: %+v", got)
	}
	run("add", "private-org/model", "--name", "defaults", "--remove-runtime-arg", "max-model-len", "--remove-runtime-arg", "max-num-seqs", "--remove-runtime-arg", "gpu-memory-utilization", "--yes").AssertSuccess(t).AssertNotContains(t, "Applied configuration fixes")
	if len(read().Images[3].Inference.RuntimeArgs) != 0 {
		t.Fatal("explicit zeros did not restore defaults")
	}
	run("add", "private-org/model", "--name", "different-runtime", "--runtime", "vllm@v0.32.0", "--yes").AssertSuccess(t).
		AssertContains(t, "Related fix").AssertContains(t, "vllm@v0.36.0").AssertContains(t, "--runtime-arg max-num-seqs=64").
		AssertContains(t, "unverified with vllm@v0.32.0").AssertContains(t, "pass the flag explicitly").
		AssertNotContains(t, "Apply --runtime-arg max-num-seqs").AssertNotContains(t, "Applied configuration fixes")
	if got := read().Images[4]; len(got.Inference.RuntimeArgs) != 0 || got.Resolved.Inference.RuntimeArgs["max-num-seqs"] != "" || got.Resolved.Runtime.Tag != "v0.32.0" {
		t.Fatalf("runtime suggestion changed the plan: %+v", got)
	}
	run("add", "private-org/model", "--name", "different-both", "--runtime", "vllm@v0.32.0", "--instance-type", "g6.xlarge", "--yes").AssertSuccess(t).
		AssertNotContains(t, "Related fix").AssertNotContains(t, "--runtime-arg max-num-seqs=64")
	run("add", "private-org/model", "--name", "explicit", "--runtime", "vllm@v0.32.0", "--runtime-arg", "max-num-seqs=32", "--yes").AssertSuccess(t).
		AssertNotContains(t, "Related fix").AssertNotContains(t, "--runtime-arg max-num-seqs=64")
	if got := read().Images[6]; got.Inference.RuntimeArgs["max-num-seqs"] != "32" || got.Resolved.Inference.RuntimeArgs["max-num-seqs"] != "32" {
		t.Fatalf("explicit limit lost: %+v", got)
	}
	outside.Run("ic", "remove", id).AssertSuccess(t)
	inferencefix.Observe(t.Context(), repo, []state.Image{si}, false)()
	outside.Run("ic", "list").AssertSuccess(t).AssertNotContains(t, id).AssertContains(t, "Community")
	outside.Run("inference-config", "show", id).AssertFailed(t)
	run("add", "private-org/model", "--name", "after", "--yes").AssertSuccess(t).AssertNotContains(t, "Applied configuration fixes")
}

func TestInferenceConfigBuiltInsAndAlias(t *testing.T) {
	h := NewTestHelper(t)
	home := t.TempDir()
	env := []string{"HOME=" + home}
	h.RunWithEnv(env, "--help").AssertSuccess(t).AssertContains(t, "inference-config")
	h.RunWithEnv(env, "ic", "--help").AssertSuccess(t).AssertContains(t, "Community catalog").AssertNotContains(t, "built-in")
	h.RunWithEnv(env, "ic", "update").AssertFailed(t).AssertContains(t, "LVX_COMMUNITY_OFFLINE=1")
	if inferencefix.CommunityRepository == "" {
		h.RunWithEnv(append(env, "LVX_COMMUNITY_OFFLINE="), "ic", "update").AssertFailed(t).AssertContains(t, "not configured").AssertContains(t, "lvx ic list")
	}
	full := h.RunWithEnv(env, "inference-config", "list").AssertSuccess(t).AssertNotContains(t, "Built-in")
	short := h.RunWithEnv(env, "ic", "list").AssertSuccess(t)
	if full.Output != short.Output {
		t.Fatal("alias and full command differ")
	}
	for _, text := range []string{"Source", "Community", "Model rule", "Build fix", "Qwen3.5", "qwen3.5-9b-scheduler", "Ministral 3", "Gemma 4", "--runtime-arg max-num-seqs=128"} {
		short.AssertContains(t, text)
	}
	for _, rule := range catalog.ModelRules() {
		shown := h.RunWithEnv(env, "inference-config", "show", rule.ID).AssertSuccess(t)
		assertInferenceYAML(t, shown.Output, rule)
		if rule.Parser == "" {
			shown.AssertNotContains(t, "reasoning_parser:")
		}
	}
	for _, fix := range catalog.BuildFixes() {
		shown := h.RunWithEnv(env, "ic", "show", fix.ID).AssertSuccess(t)
		assertInferenceYAML(t, shown.Output, fix)
		if fix.Alternative != "" {
			shown.AssertNotContains(t, "inference:")
		}
	}
	for _, action := range []string{"remove", "contribute"} {
		for _, id := range []string{"gemma-4", "qwen3.5-9b-scheduler"} {
			h.RunWithEnv(env, "ic", action, id).AssertFailed(t).AssertContains(t, "Community catalog").AssertContains(t, "read-only")
		}
	}
	if _, err := os.Stat(filepath.Join(home, ".lvx-deploy", "inference-configs.yaml")); !os.IsNotExist(err) {
		t.Fatal("inspecting Community entries created a local catalog")
	}
}

func assertInferenceYAML(t *testing.T, output string, want any) {
	t.Helper()
	if strings.ContainsAny(output, "\x1b•") {
		t.Fatalf("unexpected styling in YAML: %q", output)
	}
	var got map[string]any
	if err := yaml.Unmarshal([]byte(output), &got); err != nil || len(got) == 0 {
		t.Fatalf("expected one YAML mapping, got %q (%v)", output, err)
	}
	expected, err := repository.MarshalYAML(want)
	if err != nil {
		t.Fatal(err)
	}
	if output != string(expected) {
		t.Fatalf("show output differs from catalog entry:\n%s\nwant:\n%s", output, expected)
	}
}

func TestImageRuntimeArgEditsOffline(t *testing.T) {
	h := NewTestHelper(t)
	t.Setenv("HOME", t.TempDir())
	h.InitProject("offline-tuning", "us-east-1").AssertSuccess(t)
	h.RunWithEnv(stubHFPipelineEnv(t, "text-generation"), "image", "add", "org/model", "--name", "trial",
		"--runtime-arg", "enforce-eager", "--yes").AssertSuccess(t)
	repo := repository.NewWithPaths(filepath.Join(h.tempDir, defaults.PlanFileName), filepath.Join(h.tempDir, defaults.StateFileName))
	read := func() plan.Project {
		t.Helper()
		p, err := repo.ReadPlan()
		if err != nil || len(p.Images) != 1 {
			t.Fatalf("read plan: %v", err)
		}
		return p
	}
	p := read()
	// No region makes EC2 availability unchecked even with the offline offerings stub.
	p.Provider.AWS.Region = ""
	original := p.Images[0].Resolved
	original.Model.Source.HuggingFace.Config = nil
	if err := repo.WritePlan(p); err != nil {
		t.Fatal(err)
	}
	hf := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected Hugging Face request during edit: %s", r.URL.Path)
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	defer hf.Close()
	edit := func(args ...string) *CmdResult {
		return h.RunWithEnv([]string{defaults.HFRevisionAPIBaseEnv + "=" + hf.URL}, append([]string{"image", "edit", "trial"}, args...)...)
	}
	edit("--remove-runtime-arg", "enforce-eager").AssertSuccess(t)
	img := read().Images[0]
	if len(img.Inference.RuntimeArgs) != 0 || len(img.Resolved.Inference.RuntimeArgs) != 0 ||
		img.Resolved.Fingerprint == original.Fingerprint || *img.Resolved.GPU != *original.GPU ||
		img.Resolved.Architecture != original.Architecture || img.Resolved.Accelerator != original.Accelerator {
		t.Fatalf("unexpected image after switch removal: %+v", img.Resolved)
	}
	edit("--runtime-arg", "max-model-len=4096").AssertSuccess(t)
	edit("--runtime-arg", "max-model-len=8192").AssertSuccess(t)
	if got := read().Images[0].Resolved.Inference.RuntimeArgs["max-model-len"]; got != "8192" {
		t.Fatalf("edited context limit = %q", got)
	}
	edit("--remove-runtime-arg", "max-model-len", "--runtime-arg", "enforce-eager").AssertSuccess(t)
	if read().Images[0].Resolved.Fingerprint != original.Fingerprint {
		t.Fatal("restoring the original switch did not restore the fingerprint")
	}
	before := h.ReadPlanFile()
	edit("--instance-type", "g6.xlarge", "--remove-runtime-arg", "enforce-eager").AssertFailed(t).
		AssertContains(t, "project region is required").AssertNotContains(t, "using g6.xlarge")
	if h.ReadPlanFile() != before {
		t.Fatal("failed instance change changed the plan")
	}

	// A retry also uses the saved hardware, even for a non-default worker.
	p = read()
	p.Provider.AWS.Region = "us-east-1"
	if err := repo.WritePlan(p); err != nil {
		t.Fatal(err)
	}
	edit("--instance-type", "g6.xlarge", "--yes").AssertSuccess(t)
	p = read()
	img = p.Images[0]
	if img.InstanceType != "g6.xlarge" || img.Resolved.GPU.InstanceType != "g6.xlarge" || img.Resolved.GPU.Model != "L4" {
		t.Fatalf("instance change reused stale hardware: %+v", img.Resolved.GPU)
	}
	failed := state.Image{Component: state.ComponentID(img.ID), ModelID: img.ModelID, InstanceType: img.InstanceType,
		Status: state.ImageStatusError, Build: state.ImageBuild{Status: common.StagingTaskStatusFailed}}
	if err := repo.WriteState(state.Project{ID: p.ID, Images: []state.Image{failed}}); err != nil {
		t.Fatal(err)
	}
	p.Provider.AWS.Region = ""
	if err := repo.WritePlan(p); err != nil {
		t.Fatal(err)
	}
	edit("--remove-runtime-arg", "enforce-eager").AssertSuccess(t)
	p = read()
	p.Images[0].Resolved.GPU.InstanceType = "g5.xlarge"
	if err := repo.WritePlan(p); err != nil {
		t.Fatal(err)
	}
	edit("--runtime-arg", "enforce-eager").AssertFailed(t).AssertContains(t, "project region is required")
	p.Provider.AWS.Region = "us-east-1"
	p.Images[0].Resolved.GPU = nil
	if err := repo.WritePlan(p); err != nil {
		t.Fatal(err)
	}
	edit("--runtime-arg", "enforce-eager").AssertSuccess(t)
	if gpu := read().Images[0].Resolved.GPU; gpu == nil || gpu.InstanceType != "g6.xlarge" || gpu.Model != "L4" {
		t.Fatalf("missing hardware was not refreshed: %+v", gpu)
	}
}

func TestOpaqueRuntimeArgs(t *testing.T) {
	h := NewTestHelper(t)
	t.Setenv("HOME", t.TempDir())
	h.InitProject("runtime-args", "us-west-2").AssertSuccess(t)
	env := stubHFPipelineEnv(t, "text-generation")
	run := func(args ...string) *CmdResult { return h.RunWithEnv(env, append([]string{"image"}, args...)...) }
	const value = `{"input":"a b,c=d","list":[1,2]}`
	read := func() plan.Image {
		t.Helper()
		var p plan.Project
		if err := yaml.Unmarshal([]byte(h.ReadPlanFile()), &p); err != nil || len(p.Images) != 1 {
			t.Fatalf("read: %v", err)
		}
		img := p.Images[0]
		if !maps.Equal(img.Inference.RuntimeArgs, img.Resolved.Inference.RuntimeArgs) {
			t.Fatal("snapshot mismatch")
		}
		return img
	}
	run("add", "org/model", "--name", "custom", "--runtime-arg", "future_switch", "--runtime-arg", "engine-options="+value, "--runtime-arg", "max-num-seqs=0", "--runtime-arg", "gpu-memory-utilization=1.5", "--yes").AssertSuccess(t)
	first := read()
	if !maps.Equal(first.Inference.RuntimeArgs, common.RuntimeArgs{"future-switch": "", "engine-options": value, "max-num-seqs": "0", "gpu-memory-utilization": "1.5"}) {
		t.Fatal(first.Inference)
	}
	h.RunWithEnv(env, "plan").AssertSuccess(t).AssertContains(t, "future-switch").AssertContains(t, "engine-options")
	// Only the runtime knows whether two distinct option names conflict.
	run("edit", "custom", "--runtime-arg", "no-future-switch").AssertSuccess(t)
	if len(read().Inference.RuntimeArgs) != 5 {
		t.Fatal("CLI inferred a conflict between distinct options")
	}
	run("edit", "custom", "--remove-runtime-arg", "no-future-switch").AssertSuccess(t)
	before := h.ReadPlanFile()
	for _, args := range [][]string{{"--runtime-arg", "api_key=private"}, {"--runtime-arg", "port=9001"}, {"--runtime-arg", "future-switch", "--runtime-arg", "future_switch=1"}, {"--remove-runtime-arg", "name=value"}} {
		run(append([]string{"edit", "custom", "--yes"}, args...)...).AssertFailed(t)
		if h.ReadPlanFile() != before {
			t.Fatal("invalid edit changed plan")
		}
	}
	run("edit", "custom", "--runtime-arg", "engine-options=changed", "--remove-runtime-arg", "future-switch", "--yes").AssertSuccess(t)
	second := read()
	if len(second.Inference.RuntimeArgs) != 3 || second.Inference.RuntimeArgs["engine-options"] != "changed" || second.Resolved.Fingerprint == first.Resolved.Fingerprint {
		t.Fatal(second.Inference)
	}
	run("edit", "custom", "--runtime-arg", "engine-options="+value, "--runtime-arg", "future-switch", "--yes").AssertSuccess(t)
	if read().Resolved.Fingerprint != first.Resolved.Fingerprint {
		t.Fatal("argument order affected fingerprint")
	}
}
