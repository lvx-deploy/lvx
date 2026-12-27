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

package image

import (
	"bytes"
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"lvx-deploy/internal/clioutput"
	"lvx-deploy/internal/domain/components/model"
	runtimecomponent "lvx-deploy/internal/domain/components/runtime"
	"lvx-deploy/internal/ec2offer"
	"lvx-deploy/internal/instancepolicy"
	"lvx-deploy/internal/types"
	"lvx-deploy/internal/types/common"
	"lvx-deploy/internal/types/plan"
	"lvx-deploy/internal/types/state"
)

func ptrModelResolution(r plan.ModelResolution) *plan.ModelResolution {
	return &r
}

func testHFResolution(repoID, revision string) plan.ModelResolution {
	return plan.ModelResolution{
		Source: common.ModelSource{
			Type: common.ModelSourceTypeHuggingFace,
			HuggingFace: &common.ModelSourceHuggingFace{
				RepoID:   repoID,
				Revision: revision,
			},
		},
	}
}

func testRuntimeResolution(tag, digest string) plan.RuntimeResolution {
	return plan.RuntimeResolution{
		Runtime: plan.RuntimeTypeVLLM,
		Tag:     tag,
		Digest:  digest,
	}
}

func testProjectWithAssets() *types.Project {
	return &types.Project{
		Assets: types.ProjectAssets{
			Models: []plan.Model{{
				Component: plan.ComponentIDName("mdl-abc12345", "my-model"),
				Ref:       "org/model",
				Resolved: &plan.ModelResolution{
					Source: common.ModelSource{
						Type: common.ModelSourceTypeHuggingFace,
						HuggingFace: &common.ModelSourceHuggingFace{
							RepoID:   "org/model",
							Revision: "abc1234567890abcdef1234567890abcdef12345678",
						},
					},
				},
			}},
		},
	}
}

func withMockResolvers(t *testing.T, modelFn modelRefResolver, runtimeFn runtimeRefResolver) {
	t.Helper()
	oldModel := resolveModelForEnsure
	oldRuntime := resolveRuntimeForEnsure
	resolveModelForEnsure = modelFn
	resolveRuntimeForEnsure = runtimeFn
	t.Cleanup(func() {
		resolveModelForEnsure = oldModel
		resolveRuntimeForEnsure = oldRuntime
	})
}

func TestEnsureModel_FindByIDNameRef(t *testing.T) {
	project := testProjectWithAssets()

	got, created, err := ensureModel(context.Background(), project, "mdl-abc12345")
	if err != nil || created || got.ID != "mdl-abc12345" {
		t.Fatalf("find by id: got=%+v created=%v err=%v", got, created, err)
	}

	got, created, err = ensureModel(context.Background(), project, "my-model")
	if err != nil || created || got.Name != "my-model" {
		t.Fatalf("find by name: got=%+v created=%v err=%v", got, created, err)
	}

	got, created, err = ensureModel(context.Background(), project, "org/model")
	if err != nil || created || got.Ref != "org/model" {
		t.Fatalf("find by ref: got=%+v created=%v err=%v", got, created, err)
	}
}

func TestEnsureModel_MissingIDErrors(t *testing.T) {
	project := testProjectWithAssets()
	_, _, err := ensureModel(context.Background(), project, "mdl-missing1")
	if err == nil {
		t.Fatal("expected error for missing model id")
	}
}

func TestEnsureModel_FindByRefPrefix(t *testing.T) {
	project := &types.Project{
		Assets: types.ProjectAssets{
			Models: []plan.Model{
				{
					Component: plan.ComponentIDName("mdl-aaaaaaaa", "llama-1b"),
					Ref:       "meta-llama/Llama-3.2-1B",
					Resolved:  ptrModelResolution(testHFResolution("meta-llama/Llama-3.2-1B", "abc1234567890abcdef1234567890abcdef12345678")),
				},
				{
					Component: plan.ComponentIDName("mdl-bbbbbbbb", "llama-3b"),
					Ref:       "meta-llama/Llama-3.2-3B",
					Resolved:  ptrModelResolution(testHFResolution("meta-llama/Llama-3.2-3B", "def1234567890abcdef1234567890abcdef12345678")),
				},
			},
		},
	}

	got, created, err := ensureModel(context.Background(), project, "meta-llama/Llama-3.2-1")
	if err != nil || created || got.ID != "mdl-aaaaaaaa" {
		t.Fatalf("find by ref prefix: got=%+v created=%v err=%v", got, created, err)
	}

	_, _, err = ensureModel(context.Background(), project, "meta-llama/Llama-3.2")
	if err == nil {
		t.Fatal("expected ambiguous error for ref prefix")
	}
}

func TestEnsureModel_FindByIDPrefix(t *testing.T) {
	project := testProjectWithAssets()
	got, created, err := ensureModel(context.Background(), project, "abc1234")
	if err != nil || created || got.ID != "mdl-abc12345" {
		t.Fatalf("find by id prefix: got=%+v created=%v err=%v", got, created, err)
	}
}

func TestEnsureModel_ReusesByResolvedHFIdentity(t *testing.T) {
	project := testProjectWithAssets()
	withMockResolvers(t,
		func(_ context.Context, _ string) (model.RefResolveDetail, error) {
			return model.RefResolveDetail{Resolution: testHFResolution("org/model", "abc1234567890abcdef1234567890abcdef12345678")}, nil
		},
		nil,
	)

	got, created, err := ensureModel(context.Background(), project, "org/model:main")
	if err != nil || created || got.ID != "mdl-abc12345" {
		t.Fatalf("reuse by resolved identity: got=%+v created=%v err=%v", got, created, err)
	}
}

func TestEnsureRuntime_DefaultVLLMFromCatalog(t *testing.T) {
	project := testProjectWithAssets()
	withMockResolvers(t, nil, func(_ string, _ bool) (plan.RuntimeResolution, runtimecomponent.ResolveTrace, error) {
		return testRuntimeResolution("v0.24.0", "sha256:abc123"), runtimecomponent.ResolveTrace{}, nil
	})

	got, _, err := ensureRuntime(context.Background(), project, "")
	if err != nil || got.Digest != "sha256:abc123" {
		t.Fatalf("default vllm: got=%+v err=%v", got, err)
	}
}

func TestResolveRuntimeAndInstance_Overlaps(t *testing.T) {
	entered := make(chan struct{})
	release := make(chan struct{})
	prevRuntime := resolveRuntimeForEnsure
	prevOfferings := lookupRegionOfferings
	t.Cleanup(func() {
		resolveRuntimeForEnsure = prevRuntime
		lookupRegionOfferings = prevOfferings
	})
	resolveRuntimeForEnsure = func(string, bool) (plan.RuntimeResolution, runtimecomponent.ResolveTrace, error) {
		close(entered)
		select {
		case <-release:
		case <-time.After(2 * time.Second):
			return plan.RuntimeResolution{}, runtimecomponent.ResolveTrace{}, fmt.Errorf("timed out waiting for offerings lookup")
		}
		return testRuntimeResolution("v0.32.0", "sha256:abc"), runtimecomponent.ResolveTrace{}, nil
	}
	lookupRegionOfferings = func(context.Context, *types.Project) instancepolicy.Offerings {
		select {
		case <-entered:
		case <-time.After(2 * time.Second):
			t.Error("runtime resolve did not start before the offerings lookup")
		}
		close(release)
		return instancepolicy.Offerings{
			Region:     "us-west-2",
			Types:      map[string]struct{}{ec2offer.DefaultGPU.Type: {}},
			Shapes:     []ec2offer.GPUShape{ec2offer.DefaultGPU},
			HaveShapes: true,
			Checked:    true,
		}
	}
	buf := &bytes.Buffer{}
	ctx := clioutput.WithPresenter(context.Background(), clioutput.NewTestConsolePresenter(buf, buf))
	_, resolved, choice, err := resolveRuntimeAndInstance(ctx, projectInRegion("us-west-2"), "", "")
	if err != nil || !resolved || choice.Type != ec2offer.DefaultGPU.Type {
		t.Fatalf("resolved=%v choice=%#v err=%v", resolved, choice, err)
	}
	if !strings.Contains(buf.String(), "Resolving runtime") || strings.Contains(buf.String(), "Using ") {
		t.Fatalf("output = %q", buf.String())
	}
}

func TestEnsureRuntime_FromCatalogRef(t *testing.T) {
	project := testProjectWithAssets()
	withMockResolvers(t, nil, func(ref string, _ bool) (plan.RuntimeResolution, runtimecomponent.ResolveTrace, error) {
		if ref != "vllm" {
			t.Fatalf("ref = %q", ref)
		}
		return testRuntimeResolution("v0.24.0", "sha256:abc123"), runtimecomponent.ResolveTrace{}, nil
	})

	got, _, err := ensureRuntime(context.Background(), project, "vllm")
	if err != nil || got.Runtime != plan.RuntimeTypeVLLM {
		t.Fatalf("catalog ref: got=%+v err=%v", got, err)
	}
}

func TestEnsureModel_InvalidHFRefErrors(t *testing.T) {
	project := &types.Project{}
	_, _, err := ensureModel(context.Background(), project, "not-a-valid-ref")
	if err == nil {
		t.Fatal("expected validation error for invalid HF ref")
	}
}

func TestFindModelByRef(t *testing.T) {
	project := testProjectWithAssets()
	if findModelByRef(project, "org/model") == nil {
		t.Fatal("expected model by ref")
	}
}

func TestEnsureModel_DedupeDoesNotDuplicate(t *testing.T) {
	project := testProjectWithAssets()
	before := len(project.Assets.Models)
	_, created, err := ensureModel(context.Background(), project, "org/model")
	if err != nil || created {
		t.Fatalf("ensureModel: created=%v err=%v", created, err)
	}
	if len(project.Assets.Models) != before {
		t.Fatalf("model count changed: got %d want %d", len(project.Assets.Models), before)
	}
}

func TestPickPreferredModel_PrefersReadyState(t *testing.T) {
	project := &types.Project{
		Assets: types.ProjectAssets{
			Models: []plan.Model{
				{
					Component: plan.ComponentID("mdl-pending1"),
					Resolved: &plan.ModelResolution{
						Source: common.ModelSource{
							Type: common.ModelSourceTypeHuggingFace,
							HuggingFace: &common.ModelSourceHuggingFace{
								RepoID:   "org/model",
								Revision: "abc1234567890abcdef1234567890abcdef12345678",
							},
						},
					},
				},
				{
					Component: plan.ComponentID("mdl-ready001"),
					Resolved: &plan.ModelResolution{
						Source: common.ModelSource{
							Type: common.ModelSourceTypeHuggingFace,
							HuggingFace: &common.ModelSourceHuggingFace{
								RepoID:   "org/model",
								Revision: "abc1234567890abcdef1234567890abcdef12345678",
							},
						},
					},
				},
			},
			StateModels: []state.Model{
				{Component: state.ComponentID("mdl-pending1"), Status: state.ModelStatusStaging},
				{Component: state.ComponentID("mdl-ready001"), Status: state.ModelStatusReady},
			},
		},
	}

	resolved := testHFResolution("org/model", "abc1234567890abcdef1234567890abcdef12345678")
	got := pickPreferredModel(findModelsByHFResolution(project, resolved), project.Assets.StateModels)
	if got == nil || got.ID != "mdl-ready001" {
		t.Fatalf("pickPreferredModel: got=%v want mdl-ready001", got)
	}
}

func TestEnsureModel_NewHF_DoesNotAppendPlanModel(t *testing.T) {
	project := &types.Project{}
	withMockResolvers(t,
		func(_ context.Context, _ string) (model.RefResolveDetail, error) {
			return model.RefResolveDetail{Resolution: testHFResolution("org/new-model", "abc1234567890abcdef1234567890abcdef12345678")}, nil
		},
		nil,
	)

	got, created, err := ensureModel(context.Background(), project, "org/new-model")
	if err != nil {
		t.Fatal(err)
	}
	if created {
		t.Fatal("expected created=false for ephemeral HF model")
	}
	if len(project.Assets.Models) != 0 {
		t.Fatalf("plan models = %d, want 0", len(project.Assets.Models))
	}
	if got == nil || got.ID == "" {
		t.Fatal("expected ephemeral model with ID")
	}
	if got.Resolved == nil || got.Resolved.Source.HFRepoID() != "org/new-model" {
		t.Fatalf("resolved = %+v", got.Resolved)
	}
	if got.OnDeploy != "" {
		t.Fatalf("on_deploy = %q, want empty", got.OnDeploy)
	}
}

func TestEnsureModel_ReusesStateOnlyReadyModel(t *testing.T) {
	resolved := testHFResolution("org/model", "abc1234567890abcdef1234567890abcdef12345678")
	project := &types.Project{
		Assets: types.ProjectAssets{
			StateModels: []state.Model{{
				Component: state.ComponentID("mdl-frombuild"),
				Status:    state.ModelStatusReady,
				Source:    resolved.Source,
			}},
		},
	}
	withMockResolvers(t,
		func(_ context.Context, _ string) (model.RefResolveDetail, error) {
			return model.RefResolveDetail{Resolution: resolved}, nil
		},
		nil,
	)

	got, created, err := ensureModel(context.Background(), project, "org/model:main")
	if err != nil || created {
		t.Fatalf("reuse state-only: got=%+v created=%v err=%v", got, created, err)
	}
	if len(project.Assets.Models) != 0 {
		t.Fatalf("plan models = %d, want 0", len(project.Assets.Models))
	}
	if got.ID != "mdl-frombuild" {
		t.Fatalf("model id = %q, want mdl-frombuild", got.ID)
	}
}

func TestAddNew_NonTextPipelineFailsBeforeRuntimeResolution(t *testing.T) {
	var gotRef string
	withMockResolvers(t, nil, recordRuntimeRef(&gotRef))
	project := projectWithPipelineTag("text-to-video")
	buf := &bytes.Buffer{}
	ctx := clioutput.WithPresenter(context.Background(), clioutput.NewTestConsolePresenter(buf, buf))

	got, err := (&adder{}).AddNew(ctx, &ImageAddOptions{Model: "mdl-abc12345"}, project)
	if err == nil || got.ID != "" {
		t.Fatalf("got=%v err=%v, want rejection", got, err)
	}
	if gotRef != "" {
		t.Fatalf("runtime resolved before pipeline rejection: %q", gotRef)
	}
	for _, want := range []string{"pipeline text-to-video", "inference images require text-generation", "pipeline_tag is text-generation"} {
		if !strings.Contains(buf.String(), want) {
			t.Fatalf("output missing %q: %s", want, buf.String())
		}
	}
}

func TestAddNew_TextGenerationStaysOnVLLM(t *testing.T) {
	var gotRef string
	withMockResolvers(t, nil, recordRuntimeRef(&gotRef))
	project := projectWithPipelineTag("text-generation")
	buf := &bytes.Buffer{}
	ctx := clioutput.WithPresenter(context.Background(), clioutput.NewTestConsolePresenter(buf, buf))

	got, err := (&adder{}).AddNew(ctx, &ImageAddOptions{Model: "mdl-abc12345"}, project)
	if err != nil {
		t.Fatal(err)
	}
	img := got
	if gotRef != "vllm" || img.Resolved.Runtime.Type != plan.RuntimeTypeVLLM {
		t.Fatalf("ref = %q runtime = %q", gotRef, img.Resolved.Runtime.Type)
	}
	if strings.Contains(buf.String(), "for pipeline") {
		t.Fatalf("output = %q", buf.String())
	}
	if prompts := (&Handler{}).AddConfirmPrompts(project, img, nil); len(prompts) != 0 {
		t.Fatalf("prompts = %v", prompts)
	}
}

func TestAddNew_ExplicitRuntimeDoesNotOverridePipelineScope(t *testing.T) {
	var gotRef string
	withMockResolvers(t, nil, recordRuntimeRef(&gotRef))
	project := projectWithPipelineTag("text-to-video")
	buf := &bytes.Buffer{}
	ctx := clioutput.WithPresenter(context.Background(), clioutput.NewTestConsolePresenter(buf, buf))

	got, err := (&adder{}).AddNew(ctx, &ImageAddOptions{
		Model:   "mdl-abc12345",
		Runtime: "vllm",
	}, project)
	if err == nil || got.ID != "" {
		t.Fatalf("got=%v err=%v, want rejection", got, err)
	}
	if gotRef != "" {
		t.Fatalf("runtime resolved before pipeline rejection: %q", gotRef)
	}
	if !strings.Contains(buf.String(), "changing the runtime cannot enable this pipeline") {
		t.Fatalf("output = %q", buf.String())
	}
}

func TestAddNew_EmbeddingPipelineFailsBeforeRuntimeResolution(t *testing.T) {
	var gotRef string
	withMockResolvers(t, nil, recordRuntimeRef(&gotRef))
	project := projectWithPipelineTag("feature-extraction")
	buf := &bytes.Buffer{}
	ctx := clioutput.WithPresenter(context.Background(), clioutput.NewTestConsolePresenter(buf, buf))

	got, err := (&adder{}).AddNew(ctx, &ImageAddOptions{Model: "mdl-abc12345"}, project)
	if err == nil || got.ID != "" {
		t.Fatalf("got=%v err=%v, want rejection", got, err)
	}
	if gotRef != "" {
		t.Fatalf("runtime resolved before pipeline rejection: %q", gotRef)
	}
	if !strings.Contains(buf.String(), "pipeline feature-extraction") {
		t.Fatalf("output = %q", buf.String())
	}
}

func TestAddNew_MissingPipelineRequiresExplicitRuntime(t *testing.T) {
	var gotRef string
	withMockResolvers(t, nil, recordRuntimeRef(&gotRef))
	project := projectWithPipelineTag("")
	buf := &bytes.Buffer{}
	ctx := clioutput.WithPresenter(context.Background(), clioutput.NewTestConsolePresenter(buf, buf))

	got, err := (&adder{}).AddNew(ctx, &ImageAddOptions{Model: "mdl-abc12345"}, project)
	if err == nil || got.ID != "" || gotRef != "" {
		t.Fatalf("got=%v ref=%q err=%v, want pre-resolve rejection", got, gotRef, err)
	}
	for _, want := range []string{"no Hugging Face pipeline metadata", "lvx image add mdl-abc12345 --runtime vllm"} {
		if !strings.Contains(buf.String(), want) {
			t.Fatalf("output missing %q: %s", want, buf.String())
		}
	}
}

func TestAddNew_MissingPipelineExplicitRuntimeIsUnverifiedOnce(t *testing.T) {
	var gotRef string
	withMockResolvers(t, nil, recordRuntimeRef(&gotRef))
	project := projectWithPipelineTag("")
	opts := &ImageAddOptions{Model: "mdl-abc12345", Runtime: "vllm"}

	got, err := (&adder{}).AddNew(context.Background(), opts, project)
	if err != nil {
		t.Fatal(err)
	}
	img := got
	if gotRef != "vllm" {
		t.Fatalf("ref = %q", gotRef)
	}
	messages := (&Handler{}).AddPostMessages(context.Background(), project, img, opts)
	count := 0
	for _, message := range messages {
		if message.Code == clioutput.WarnInferencePipelineMetadataUnverified {
			count++
		}
	}
	if count != 1 {
		t.Fatalf("unverified notices = %d, messages=%v", count, messages)
	}
}

func projectWithPipelineTag(tag string) *types.Project {
	project := testProjectWithAssets()
	project.Assets.Models[0].Resolved.Source.HuggingFace.PipelineTag = tag
	return project
}

func recordRuntimeRef(got *string) runtimeRefResolver {
	return func(ref string, _ bool) (plan.RuntimeResolution, runtimecomponent.ResolveTrace, error) {
		*got = ref
		res := testRuntimeResolution("v0.21.0", "sha256:abc123")
		return res, runtimecomponent.ResolveTrace{}, nil
	}
}

func TestImageRuntimeResolutionPreservesSnapshotWithoutRuntimeEdit(t *testing.T) {
	withMockResolvers(t, nil, func(_ string, _ bool) (plan.RuntimeResolution, runtimecomponent.ResolveTrace, error) {
		t.Fatal("unexpected runtime lookup")
		return plan.RuntimeResolution{}, runtimecomponent.ResolveTrace{}, nil
	})
	img := &plan.Image{Resolved: &plan.ImageResolution{Runtime: plan.ImageRuntimeSnapshot{Type: plan.RuntimeTypeVLLM, Tag: "v0.9.0", Digest: "sha256:existing", UpstreamImageRef: "docker.io/vllm/vllm-openai@sha256:existing"}}}
	got, err := imageRuntimeResolution(context.Background(), nil, img, &ImageEditOptions{InstanceTypeSet: true})
	if err != nil || got.Tag != "v0.9.0" || got.Digest != "sha256:existing" || got.UpstreamImageRef != img.Resolved.Runtime.UpstreamImageRef {
		t.Fatalf("runtime = %+v, %v", got, err)
	}
}

func TestLatestResolutionFailureLeavesProjectUnchanged(t *testing.T) {
	project := projectInRegion("us-west-2")
	beforeModels, beforeImages := len(project.Assets.Models), len(project.Assets.Images)
	resolved := testHFResolution("org/new-model", "commit123")
	resolved.Source.HuggingFace.PipelineTag = "text-generation"
	withMockResolvers(t,
		func(_ context.Context, _ string) (model.RefResolveDetail, error) {
			return model.RefResolveDetail{Resolution: resolved}, nil
		},
		func(ref string, _ bool) (plan.RuntimeResolution, runtimecomponent.ResolveTrace, error) {
			if ref != "vllm:latest" {
				t.Fatalf("runtime ref = %q", ref)
			}
			return plan.RuntimeResolution{}, runtimecomponent.ResolveTrace{}, fmt.Errorf("release unavailable")
		})
	old := lookupRegionOfferings
	lookupRegionOfferings = func(context.Context, *types.Project) instancepolicy.Offerings { return instancepolicy.Offerings{} }
	t.Cleanup(func() { lookupRegionOfferings = old })
	_, err := (&adder{}).AddNew(context.Background(), &ImageAddOptions{Model: "org/new-model", Runtime: "vllm@latest"}, project)
	if err == nil || !strings.Contains(err.Error(), "release unavailable") {
		t.Fatalf("error = %v", err)
	}
	if len(project.Assets.Models) != beforeModels || len(project.Assets.Images) != beforeImages {
		t.Fatalf("project changed: %+v", project.Assets)
	}
}
