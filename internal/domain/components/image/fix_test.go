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
	"maps"
	"strings"
	"testing"

	"lvx-deploy/internal/catalog"
	"lvx-deploy/internal/clioutput"
	"lvx-deploy/internal/inferencefix"
	"lvx-deploy/internal/types/common"
	"lvx-deploy/internal/types/plan"
)

func TestBuiltInFixNoticeAndExplicitOverride(t *testing.T) {
	t.Setenv("LVX_COMMUNITY_OFFLINE", "1")
	target := catalog.InferenceTarget{
		RepoID: "Qwen/Qwen3.5-9B", Revision: "c202236235762e1c871ad0ccb60c8ee5ba337b9a",
		Runtime: plan.RuntimeTypeVLLM, Tag: "v0.34.0", Digest: "sha256:20fdb089454afbb324efa4110a2c025ff7b27cc1a086e07aa580b18df8ad1ce1",
		InstanceType: "g6.2xlarge",
	}
	t.Setenv("HOME", t.TempDir())
	o := ImageAddOptions{}
	settings, err := o.settingsForAdd(t.Context(), target)
	if err != nil || settings.RuntimeArgs["max-num-seqs"] != "128" {
		t.Fatalf("wrong Qwen fix: %+v", settings)
	}
	img := plan.Image{InstanceType: target.InstanceType, Resolved: &plan.ImageResolution{
		Model:   plan.ImageModelSnapshot{Source: common.ModelSource{HuggingFace: &common.ModelSourceHuggingFace{RepoID: target.RepoID}}},
		Runtime: plan.ImageRuntimeSnapshot{Type: target.Runtime, Tag: target.Tag, Digest: target.Digest},
	}}
	if err := applyInference(img.Resolved, settings); err != nil || !maps.Equal(img.Resolved.Inference.RuntimeArgs, settings.RuntimeArgs) {
		t.Fatalf("failed to pin scheduler: %+v, %v", img.Resolved, err)
	}
	hints := tuningHints(img, o.appliedFixes)
	if len(hints) != 1 || !strings.Contains(hints[0].Details, "Qwen/Qwen3.5-9B with vllm@v0.34.0 on g6.2xlarge") || !strings.Contains(hints[0].Details, "Community catalog • --runtime-arg max-num-seqs=128") {
		t.Fatalf("missing catalog notice: %+v", hints)
	}
	for _, opt := range []ImageAddOptions{{RuntimeArgs: []string{"max-num-seqs=64"}}, {RemoveRuntimeArgs: []string{"max-num-seqs"}}} {
		got, err := opt.settingsForAdd(t.Context(), target)
		if err != nil || got.RuntimeArgs["max-num-seqs"] == "128" || len(opt.appliedFixes) > 0 {
			t.Fatalf("override ignored: %+v", got)
		}
	}
	candidate := target
	candidate.Tag = "v0.36.0"
	candidate.Digest = "sha256:690e6f539ad5745f0637f6eb0aff180733778e80c3a15fbed66952b131456aa2"
	if got, err := o.settingsForAdd(t.Context(), candidate); err != nil || len(got.RuntimeArgs) != 0 || len(o.appliedFixes) != 0 {
		t.Fatalf("candidate inherited the 0.34.0 scheduler fix: %+v, %v", got, err)
	}
	for _, instance := range []string{"g5.xlarge", "g6.xlarge", "g6e.2xlarge"} {
		target.InstanceType = instance
		if got, err := o.settingsForAdd(t.Context(), target); err != nil || len(got.RuntimeArgs) != 0 || len(o.appliedFixes) != 0 {
			t.Fatalf("unproven fix on %s: %+v", instance, got)
		}
	}
}

func TestExactFixSelection(t *testing.T) {
	target := catalog.InferenceTarget{RepoID: "org/model", Revision: "rev", Runtime: plan.RuntimeTypeVLLM, Tag: "v0.34.0", Digest: "sha256:a", InstanceType: "g6.xlarge"}
	seq := inferencefix.Fix{InferenceTarget: target, Inference: plan.ImageInference{RuntimeArgs: map[string]string{"max-num-seqs": "64"}}}
	for _, change := range []func(*catalog.InferenceTarget){
		func(v *catalog.InferenceTarget) { v.RepoID = "org/other" },
		func(v *catalog.InferenceTarget) { v.Revision = "next" },
		func(v *catalog.InferenceTarget) { v.Runtime = "other" },
		func(v *catalog.InferenceTarget) { v.Tag = "v0.35.0" },
		func(v *catalog.InferenceTarget) { v.Digest = "sha256:b" },
		func(v *catalog.InferenceTarget) { v.InstanceType = "g6.2xlarge" },
	} {
		other := target
		change(&other)
		o := ImageAddOptions{}
		if got, err := o.selectSettings(t.Context(), other, inferencefix.Matches(other, []inferencefix.Fix{seq}, nil), false); err != nil || len(got.RuntimeArgs) != 0 {
			t.Fatalf("matched %+v", other)
		}
	}
	built := []inferencefix.Fix{{InferenceTarget: target, Automatic: true, Inference: plan.ImageInference{RuntimeArgs: map[string]string{"max-num-seqs": "128"}}}, {InferenceTarget: target, Automatic: true, Inference: plan.ImageInference{RuntimeArgs: map[string]string{"future-switch": ""}}}}
	local := []inferencefix.Fix{seq, {InferenceTarget: target, Alternative: "g6.2xlarge"}}
	for _, tc := range []struct{ prompt, accept bool }{{false, true}, {true, false}, {true, true}} {
		presenter := clioutput.NewMockPresenter()
		presenter.ConfirmResponse = tc.accept
		ctx := clioutput.WithPresenter(t.Context(), presenter)
		o := ImageAddOptions{}
		got, err := o.selectSettings(ctx, target, inferencefix.Matches(target, local, built), tc.prompt)
		want := map[string]string{"future-switch": ""}
		if tc.prompt && tc.accept {
			want["max-num-seqs"] = "64"
		}
		if err != nil || !maps.Equal(got.RuntimeArgs, want) || tc.prompt != (len(presenter.Confirmations) == 1) || o.InstanceType != "" {
			t.Fatalf("selection %+v, prompts %v", got, presenter.Confirmations)
		}
	}
}

func TestRelatedFixConfirmation(t *testing.T) {
	target := catalog.InferenceTarget{RepoID: "org/model", Revision: "commit", Runtime: plan.RuntimeTypeVLLM, Tag: "v0.34.0", Digest: "sha256:current", InstanceType: "g6.xlarge"}
	old := target
	old.Tag, old.Digest = "v0.32.0", "sha256:older"
	for _, tc := range []struct {
		name                     string
		interactive, yes, accept bool
		wantPrompts              int
	}{
		{"accept", true, false, true, 1},
		{"decline", true, false, false, 1},
		{"yes never opts in", true, true, true, 0},
		{"noninteractive", false, false, true, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for _, settings := range []plan.ImageInference{{RuntimeArgs: map[string]string{"future-option": "opaque"}}, {RuntimeArgs: map[string]string{"switch": ""}}} {
				presenter := clioutput.NewMockPresenter()
				presenter.ConfirmResponse = tc.accept
				ctx := clioutput.WithPresenter(t.Context(), presenter)
				fix := inferencefix.Fix{InferenceTarget: old, Inference: settings}
				matches := inferencefix.Matches(target, []inferencefix.Fix{fix}, nil)
				o := ImageAddOptions{}
				o.Yes = tc.yes
				got, err := o.selectSettings(ctx, target, matches, tc.interactive)
				if err != nil {
					t.Fatal(err)
				}
				if len(presenter.Confirmations) != tc.wantPrompts {
					t.Fatalf("prompts: %v", presenter.Confirmations)
				}
				accepted := tc.wantPrompts == 1 && tc.accept
				if accepted {
					if !maps.Equal(got.RuntimeArgs, settings.RuntimeArgs) || len(o.appliedFixes) != 1 || !strings.Contains(o.appliedFixes[0], "confirmed from vllm@v0.32.0") {
						t.Fatalf("confirmed setting missing: %+v %+v", got, o)
					}
					r := plan.ImageResolution{Fingerprint: "base"}
					if err := applyInference(&r, got); err != nil || r.Fingerprint == "base" || !maps.Equal(r.Inference.RuntimeArgs, settings.RuntimeArgs) {
						t.Fatalf("accepted fix was not pinned: %v %+v", err, r)
					}
				} else if len(got.RuntimeArgs) != 0 || len(o.appliedFixes) > 0 {
					t.Fatalf("unconfirmed fix applied: %+v", got)
				}
			}
		})
	}
}

func TestRelatedFixNeverOverridesIntentOrChangesHardware(t *testing.T) {
	target := catalog.InferenceTarget{RepoID: "org/model", Revision: "commit", Runtime: plan.RuntimeTypeVLLM, Tag: "v0.34.0", Digest: "sha256:current", InstanceType: "g6.xlarge"}
	f := inferencefix.Fix{InferenceTarget: target, Inference: plan.ImageInference{RuntimeArgs: map[string]string{"max-num-seqs": "64"}}}
	f.Tag = "v0.32.0"
	other := f
	other.Tag = target.Tag
	other.InstanceType = "g5.xlarge"
	hardware := f
	hardware.Inference = plan.ImageInference{}
	hardware.Alternative = "g6.2xlarge"
	for _, tc := range []struct {
		fix  inferencefix.Fix
		opts ImageAddOptions
	}{
		{other, ImageAddOptions{}}, {hardware, ImageAddOptions{}},
		{f, ImageAddOptions{RemoveRuntimeArgs: []string{"max-num-seqs"}}}, {f, ImageAddOptions{RuntimeArgs: []string{"max-num-seqs=32"}}},
	} {
		presenter := clioutput.NewMockPresenter()
		ctx := clioutput.WithPresenter(t.Context(), presenter)
		matches := inferencefix.Matches(target, nil, []inferencefix.Fix{tc.fix})
		got, err := tc.opts.selectSettings(ctx, target, matches, true)
		if err != nil || len(got.RuntimeArgs) != len(tc.opts.RuntimeArgs) || tc.opts.InstanceType != "" || len(presenter.Confirmations) != 0 || len(tc.opts.appliedFixes) != 0 {
			t.Fatalf("unexpected related selection: %+v %v", got, presenter.Confirmations)
		}
	}
}
