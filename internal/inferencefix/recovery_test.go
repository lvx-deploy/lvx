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
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"lvx-deploy/internal/catalog"
	"lvx-deploy/internal/inferencepolicy"
	"lvx-deploy/internal/types/common"
	"lvx-deploy/internal/types/plan"
	"lvx-deploy/internal/types/state"
)

func build(settings plan.ImageInference, instance string) plan.Image {
	src := common.ModelSource{Type: common.ModelSourceTypeHuggingFace, HuggingFace: &common.ModelSourceHuggingFace{RepoID: "private-org/model", Revision: "private-rev"}}
	return plan.Image{Component: plan.ComponentID("img-test"), ModelID: "mdl-test", InstanceType: instance, Inference: settings, Resolved: &plan.ImageResolution{Fingerprint: "hash", Model: plan.ImageModelSnapshot{Source: src}, Runtime: plan.ImageRuntimeSnapshot{Type: plan.RuntimeTypeVLLM, Tag: "v0.34.0", Digest: "sha256:private"}, Architecture: "x86_64", Inference: settings}}
}

func TestRecoveryRequiresOneRelevantChangeAndExactSuccess(t *testing.T) {
	first := build(plan.ImageInference{RuntimeArgs: map[string]string{"max-num-seqs": "128", "max-model-len": "8192"}}, "g6.xlarge")
	task := common.StagingTask{ID: "task", ImageID: first.ID, ModelID: first.ModelID, Attempt: 1, Status: common.StagingTaskStatusFailed, Destination: common.StagingTaskDestination{AMI: &common.StagingDestinationAMI{Fingerprint: "hash", InstanceType: first.InstanceType}}}
	failed := state.Image{Component: state.ComponentID(first.ID), ModelID: first.ModelID, Status: state.ImageStatusError, Build: state.ImageBuild{Inputs: Inputs(first, 1), TaskID: "task", Status: common.StagingTaskStatusFailed}}
	task.Error = &common.StagingError{Message: "InsufficientInstanceCapacity", Diagnostics: []string{"Mamba cache blocks initialized"}}
	if FailedAttempt(failed, &task) != nil {
		t.Fatal("learned from capacity failure")
	}
	task.Error = &common.StagingError{Diagnostics: []string{"Insufficient Mamba cache blocks. private-data"}}
	task.Status = common.StagingTaskStatusCancelled
	if FailedAttempt(failed, &task) != nil {
		t.Fatal("learned from cancellation")
	}
	task.Status = common.StagingTaskStatusFailed
	retry := FailedAttempt(failed, &task)
	if retry == nil || retry.Failure != inferencepolicy.MambaCache {
		t.Fatal(retry)
	}
	next := build(plan.ImageInference{RuntimeArgs: map[string]string{"max-num-seqs": "64", "max-model-len": "8192"}}, first.InstanceType)
	next.Resolved.Fingerprint = "next"
	si := failed
	si.Status = state.ImageStatusReady
	si.InstanceType = first.InstanceType
	si.Build = state.ImageBuild{Inputs: Inputs(next, 2), Recovery: retry, Status: common.StagingTaskStatusSucceeded, Destination: state.ImageDestination{Fingerprint: "next", AMIID: "ami-private"}}
	f, ok := recovered(next, si)
	if !ok || !maps.Equal(f.Inference.RuntimeArgs, map[string]string{"max-num-seqs": "64"}) {
		t.Fatalf("unexpected fix %+v", f)
	}
	for _, change := range []func(*state.Image){
		func(s *state.Image) { s.Build.Recovery = nil },
		func(s *state.Image) { s.Build.Destination.AMIID = "" },
		func(s *state.Image) { s.Status = state.ImageStatusError },
		func(s *state.Image) { s.Build.Status = common.StagingTaskStatusRunning },
		func(s *state.Image) { s.Build.Destination.Fingerprint = "old" },
		func(s *state.Image) { s.Build.Recovery.Previous.Identity = "other" },
		func(s *state.Image) { s.Build.Recovery.Previous.Attempt = 5 },
		func(s *state.Image) { s.Build.Recovery.Previous.RuntimeArgs["max-model-len"] = "16384" },
		func(s *state.Image) { s.Build.Recovery.Previous.RuntimeArgs["max-num-seqs"] = "64" },
		func(s *state.Image) { s.Build.Recovery.Previous.InstanceType = "g5.xlarge" },
		func(s *state.Image) { s.Build.Recovery.Failure = "unknown" },
	} {
		test := si
		previous := *retry
		previous.Previous.RuntimeArgs = maps.Clone(retry.Previous.RuntimeArgs)
		test.Build.Recovery = &previous
		change(&test)
		if got, ok := recovered(next, test); ok {
			t.Fatalf("recorded ambiguous fix %+v", got)
		}
	}
	for _, tc := range []struct {
		reason string
		change func(*state.ImageBuildInputs)
		want   string
	}{
		{inferencepolicy.KVCache, func(in *state.ImageBuildInputs) { in.RuntimeArgs["max-model-len"] = "16384" }, "--runtime-arg max-model-len=8192"},
		{inferencepolicy.CUDAMemory, func(in *state.ImageBuildInputs) { in.InstanceType = "g5.xlarge" }, "--instance-type g6.xlarge"},
	} {
		prev := *si.Build.Inputs
		prev.RuntimeArgs = maps.Clone(prev.RuntimeArgs)
		prev.Attempt = 1
		tc.change(&prev)
		si.Build.Recovery = &state.ImageBuildRecovery{Previous: prev, Failure: tc.reason}
		got, ok := recovered(next, si)
		if !ok || got.Change() != tc.want || got.InstanceType != prev.InstanceType {
			t.Fatal(got)
		}
	}
}

// Exercise the failure descriptions from qualification with synthetic tasks.
// The unchanged context is evidence about the build, never a learned override.
func TestQualificationCacheRecoveries(t *testing.T) {
	for _, tc := range []struct {
		diagnostic  string
		sequences   int
		instance    string
		wantFailure string
		wantChange  string
	}{
		{"max_num_seqs was 256 while only 238 Mamba cache blocks were available", 128, "g6.2xlarge", inferencepolicy.MambaCache, "--runtime-arg max-num-seqs=128"},
		{"The extensible KV cache could not allocate cache blocks", 0, "g6e.2xlarge", inferencepolicy.KVCache, "--instance-type g6e.2xlarge"},
		{"Failed to allocate KV-cache blocks", 0, "g6e.2xlarge", inferencepolicy.KVCache, "--instance-type g6e.2xlarge"},
		{"Container creation timed out", 64, "g6.2xlarge", "", ""},
		{"InsufficientInstanceCapacity", 0, "g6e.4xlarge", "", ""},
		{"24.65 GiB available for KV cache", 0, "g6e.2xlarge", "", ""},
	} {
		t.Run(tc.diagnostic, func(t *testing.T) {
			first := build(plan.ImageInference{RuntimeArgs: map[string]string{"max-model-len": "8192"}}, "g6.2xlarge")
			failed := state.Image{Component: state.ComponentID(first.ID), ModelID: first.ModelID, Status: state.ImageStatusError,
				Build: state.ImageBuild{Inputs: Inputs(first, 1), TaskID: "task", Status: common.StagingTaskStatusFailed}}
			task := common.StagingTask{ID: "task", ImageID: first.ID, ModelID: first.ModelID, Attempt: 1, Status: common.StagingTaskStatusFailed,
				Destination: common.StagingTaskDestination{AMI: &common.StagingDestinationAMI{Fingerprint: first.Resolved.Fingerprint, InstanceType: first.InstanceType}},
				Error:       &common.StagingError{Diagnostics: []string{tc.diagnostic}}}
			retry := FailedAttempt(failed, &task)
			if tc.wantFailure == "" {
				if retry != nil {
					t.Fatalf("unexpected retry candidate: %+v", retry)
				}
				return
			}
			if retry == nil || retry.Failure != tc.wantFailure {
				t.Fatalf("wrong failure: %+v", retry)
			}
			args := common.RuntimeArgs{"max-model-len": "8192"}
			if tc.sequences != 0 {
				args["max-num-seqs"] = strconv.Itoa(tc.sequences)
			}
			next := build(plan.ImageInference{RuntimeArgs: args}, tc.instance)
			next.Resolved.Fingerprint = "next"
			ready := state.Image{Component: state.ComponentID(next.ID), ModelID: next.ModelID, InstanceType: next.InstanceType, Status: state.ImageStatusReady,
				Build: state.ImageBuild{Inputs: Inputs(next, 2), Recovery: retry, Status: common.StagingTaskStatusSucceeded,
					Destination: state.ImageDestination{Fingerprint: "next", AMIID: "ami-test"}}}
			f, ok := recovered(next, ready)
			if !ok || f.InstanceType != first.InstanceType || f.Change() != tc.wantChange || f.Inference.RuntimeArgs["max-model-len"] != "" {
				t.Fatalf("wrong learned change: %+v", f)
			}
		})
	}
}

func TestLocalCatalogPrivateAtomicAndStrict(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	path := filepath.Join(home, ".lvx-deploy", "inference-configs.yaml")
	if fixes, err := List(); err != nil || len(fixes) > 0 {
		t.Fatal(fixes, err)
	}
	if _, err := os.Stat(filepath.Dir(path)); !os.IsNotExist(err) {
		t.Fatal("read created a directory")
	}
	img := build(plan.ImageInference{}, "g6.xlarge")
	f := Fix{InferenceTarget: catalog.BuildTarget(img.Resolved.Model.Source, img.Resolved.Runtime, img.InstanceType), Failure: inferencepolicy.GPUReservation, Inference: plan.ImageInference{RuntimeArgs: map[string]string{"gpu-memory-utilization": "0.85"}}, RecordedAt: time.Now().UTC()}
	if changed, err := save(f); !changed || err != nil {
		t.Fatal(changed, err)
	}
	if changed, err := save(f); changed || err != nil {
		t.Fatal(changed, err)
	}
	info, err := os.Stat(path)
	if err != nil || info.Mode().Perm() != 0600 {
		t.Fatal(info, err)
	}
	id := f.ID()
	f.Inference.RuntimeArgs = map[string]string{"gpu-memory-utilization": "0.8"}
	if changed, err := save(f); !changed || err != nil {
		t.Fatal(changed, err)
	}
	rows, err := List()
	if err != nil || len(rows) != 1 || rows[0].ID() != id || !maps.Equal(rows[0].Inference.RuntimeArgs, f.Inference.RuntimeArgs) {
		t.Fatal(rows, err)
	}
	if strings.Contains(f.draft(), "private") {
		t.Fatal("private identifier in draft")
	}
	original, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(original), "build_fixes:") || strings.Contains(string(original), "model_rules:") {
		t.Fatalf("unexpected local catalog schema: %s", original)
	}
	for _, bad := range []string{
		"", "schema_version: 2", string(original) + "\n---\nschema_version: 1", string(original) + "\nunknown: true",
		strings.Replace(string(original), "gpu-memory-utilization:", "port:", 1),
		strings.Replace(string(original), "inference:", "automatic: true\n    inference:", 1),
		string(original) + "\nmodel_rules: []\n",
		"schema_version: 1\nbuild_fixes:\n  - model_rule: qwen3.5\n    parameters: 9653104368\n    inference:\n      max_num_seqs: 1\n",
		strings.Replace(string(original), "build_fixes:", "configurations:", 1),
	} {
		if err := os.WriteFile(path, []byte(bad), 0600); err != nil {
			t.Fatal(err)
		}
		if rows, err := List(); err == nil || len(rows) != 0 {
			t.Fatal("read invalid configuration")
		}
		if _, err := save(f); err == nil {
			t.Fatal("replaced invalid catalog")
		}
		if data, err := os.ReadFile(path); err != nil || string(data) != bad {
			t.Fatal("lost invalid catalog")
		}
	}
}

func TestConcurrentProjectsKeepBothFixes(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	const count = 6
	results := make(chan error, count)
	for i := range count {
		go func() {
			img := build(plan.ImageInference{}, "g6.xlarge")
			target := catalog.BuildTarget(img.Resolved.Model.Source, img.Resolved.Runtime, img.InstanceType)
			target.Revision = fmt.Sprintf("revision%d", i)
			_, err := save(Fix{InferenceTarget: target, Failure: inferencepolicy.MambaCache, Inference: plan.ImageInference{RuntimeArgs: map[string]string{"max-num-seqs": "64"}}, RecordedAt: time.Now().UTC()})
			results <- err
		}()
	}
	for range count {
		if err := <-results; err != nil {
			t.Error(err)
		}
	}
	if rows, err := List(); err != nil || len(rows) != count {
		t.Fatalf("concurrent updates lost: %d, %v", len(rows), err)
	}
}
