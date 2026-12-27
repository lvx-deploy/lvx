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

package inferencefix

import (
	"reflect"
	"testing"

	"lvx-deploy/internal/catalog"
	"lvx-deploy/internal/types/plan"
)

func TestMatchScope(t *testing.T) {
	target := catalog.InferenceTarget{RepoID: "org/model", Revision: "commit", Runtime: plan.RuntimeTypeVLLM, Tag: "v0.34.0", Digest: "sha256:current", InstanceType: "g6.xlarge"}
	for _, tc := range []struct {
		name   string
		change func(*catalog.InferenceTarget)
		want   MatchKind
	}{
		{"exact", func(*catalog.InferenceTarget) {}, Exact},
		{"new release", func(t *catalog.InferenceTarget) { t.Tag = "v0.35.0"; t.Digest = "sha256:new" }, DifferentVersion},
		{"instance only", func(t *catalog.InferenceTarget) { t.InstanceType = "g5.xlarge" }, DifferentInstance},
		{"version and instance", func(t *catalog.InferenceTarget) { t.Tag = "v0.35.0"; t.InstanceType = "g5.xlarge" }, unrelated},
		{"replaced digest", func(t *catalog.InferenceTarget) { t.Digest = "sha256:other" }, unrelated},
		{"retagged same version", func(t *catalog.InferenceTarget) { t.Tag = "0.34.0"; t.Digest = "sha256:other" }, unrelated},
		{"instance and digest", func(t *catalog.InferenceTarget) { t.Digest = "sha256:other"; t.InstanceType = "g5.xlarge" }, unrelated},
		{"repository", func(t *catalog.InferenceTarget) { t.RepoID = "other/model"; t.Tag = "v0.35.0" }, unrelated},
		{"revision", func(t *catalog.InferenceTarget) { t.Revision = "other"; t.Tag = "v0.35.0" }, unrelated},
		{"engine", func(t *catalog.InferenceTarget) { t.Runtime = "other"; t.Tag = "v0.35.0" }, unrelated},
	} {
		t.Run(tc.name, func(t *testing.T) {
			saved := target
			tc.change(&saved)
			if got := matchKind(saved, target); got != tc.want {
				t.Fatalf("got %v, want %v", got, tc.want)
			}
		})
	}
}

func TestMatchesPreferExactPerFlagAndDeduplicate(t *testing.T) {
	target := catalog.InferenceTarget{RepoID: "org/model", Revision: "commit", Runtime: plan.RuntimeTypeVLLM, Tag: "v0.34.0", Digest: "sha256:current", InstanceType: "g6.xlarge"}
	exact := Fix{InferenceTarget: target, Inference: plan.ImageInference{RuntimeArgs: map[string]string{"max-num-seqs": "128"}}}
	old := exact
	old.Tag = "v0.32.0"
	old.Inference.RuntimeArgs = map[string]string{"max-num-seqs": "64"}
	other := old
	other.Tag = "v0.33.0"
	duplicate := old
	duplicate.Inference.RuntimeArgs = map[string]string{"max-num-seqs": "16"}
	gpu := old
	gpu.Inference = plan.ImageInference{RuntimeArgs: map[string]string{"gpu-memory-utilization": "0.9"}}
	matches := Matches(target, []Fix{old, other}, []Fix{duplicate, gpu})
	if len(matches) != 2 || !reflect.DeepEqual(matches[0].Fix, old) || !reflect.DeepEqual(matches[1].Fix, gpu) {
		t.Fatalf("duplicate suggestions: %+v", matches)
	}
	matches = Matches(target, []Fix{old}, []Fix{exact, gpu})
	if len(matches) != 2 || matches[0].Kind != Exact || !reflect.DeepEqual(matches[0].Fix, exact) || matches[1].Kind != DifferentVersion {
		t.Fatalf("wrong precedence: %+v", matches)
	}
}

func TestChangeQuotesOpaqueValues(t *testing.T) {
	fix := Fix{Inference: plan.ImageInference{RuntimeArgs: map[string]string{"options": `{"key":"it's $HOME"}`}}}
	if got, want := fix.Change(), `--runtime-arg options='{"key":"it'\''s $HOME"}'`; got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}
