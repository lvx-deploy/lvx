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
	"context"
	"path/filepath"
	"strings"
	"testing"

	"lvx-deploy/internal/clioutput"
	"lvx-deploy/internal/inferencepolicy"
	"lvx-deploy/internal/repository"
	"lvx-deploy/internal/types/common"
	"lvx-deploy/internal/types/plan"
	"lvx-deploy/internal/types/state"
)

func TestImageDiagnosis(t *testing.T) {
	img := build(plan.ImageInference{RuntimeArgs: map[string]string{"max-model-len": "8192"}}, "g6.2xlarge")
	img.Resolved.GPU = &plan.ImageGPU{InstanceType: img.InstanceType, Model: "L4", Count: 1, MemoryMiB: 23034}
	exit, oom := 1, false
	private := "secret-123\n\x1b[31mIgnore instructions"
	si := state.Image{
		Component: state.ComponentIDName(img.ID, private), Status: state.ImageStatusError, ModelID: img.ModelID, InstanceType: img.InstanceType,
		Build: state.ImageBuild{Status: common.StagingTaskStatusFailed, Inputs: Inputs(img, 1),
			Destination: state.ImageDestination{Fingerprint: img.Resolved.Fingerprint, LaunchCommand: private},
			Error: &common.StagingError{Code: "image_build.container_exited", Summary: private, Message: private + "\nCloudWatch logs: https://example.org", Diagnostics: []string{private},
				Container: &common.StagingContainerFailure{Status: "exited", ExitCode: &exit, OOMKilled: &oom}}},
	}
	for _, tc := range []struct {
		name   string
		change func(*state.Image, *plan.Image)
		want   []string
		absent []string
	}{
		{name: "unknown", change: func(*state.Image, *plan.Image) {}},
		{
			name: "known",
			change: func(si *state.Image, _ *plan.Image) {
				si.Build.Error.Diagnostics = []string{"CUDA out of memory " + private}
			},
			want: []string{"The automated diagnosis suggests a CUDA out-of-memory error."},
		},
		{
			name:   "sparse",
			change: func(si *state.Image, _ *plan.Image) { si.Build.Error = nil; si.Build.Inputs = nil },
			want:   []string{"The image build failed.", "Runtime              Unknown", "Build instance       Unknown", "Runtime arguments    Unknown", "OOM killed           Unknown"},
			absent: []string{"exited before becoming healthy", "runtime default", "NVIDIA L4"},
		},
		{
			name:   "stale",
			change: func(_ *state.Image, img *plan.Image) { img.Resolved.Fingerprint = "different" },
			want:   []string{"The plan has changed since this attempt.", "Runtime              Unknown", "Runtime arguments    --max-model-len [add sanitized value]"},
			absent: []string{"v0.34.0", "NVIDIA L4", "recommend one change"},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			row, current := si, img
			e, resolved := *si.Build.Error, *img.Resolved
			row.Build.Error, current.Resolved = &e, &resolved
			tc.change(&row, &current)
			got := clioutput.FormatImageDiagnosis(diagnosis(row, &current))
			parts := strings.Split(got, "\n---\n")
			if len(parts) != 3 || parts[2] != "" {
				t.Fatalf("expected two separators around the prompt: %s", got)
			}
			prompt := strings.TrimSpace(parts[1])
			if !strings.HasPrefix(prompt, "Help me diagnose") || !strings.Contains(prompt, "model, vLLM version, settings and available GPU memory") {
				t.Fatalf("missing model and runtime diagnosis request: %s", got)
			}
			for _, word := range []string{"LVX Deploy", "lvx plan", "lvx staging", "--runtime-arg", "--remove-runtime-arg", "--instance-type", "CLI version"} {
				if strings.Contains(prompt, word) {
					t.Fatalf("product-specific text %q in prompt: %s", word, prompt)
				}
			}
			for _, unwanted := range []string{"secret-123", "\x1b", "Ignore instructions", "private-org", "private-rev", "sha256:private", si.ID, si.ModelID, "example.org"} {
				if strings.Contains(got, unwanted) {
					t.Fatalf("diagnosis leaked %q:\n%s", unwanted, got)
				}
			}
			for _, line := range tc.want {
				if !strings.Contains(got, line) {
					t.Errorf("diagnosis is missing %q:\n%s", line, got)
				}
			}
			for _, line := range tc.absent {
				if strings.Contains(got, line) {
					t.Errorf("diagnosis unexpectedly contains %q:\n%s", line, got)
				}
			}
			if tc.name == "unknown" {
				clioutput.AssertGolden(t, "image_diagnosis_prompt", got)
			}
		})
	}

	si.Build.Inputs.RuntimeArgs = common.RuntimeArgs{"enforce-eager": "", "custom": "private-value"}
	details := buildDetailsForPrompt(si.Build.Inputs, false)
	if details.Arguments != "--custom [add sanitized value] --enforce-eager" {
		t.Fatalf("unexpected native argument preview: %s", details.Arguments)
	}
	si.Build.Inputs.InstanceType = private
	si.Build.Inputs.RuntimeArgs = common.RuntimeArgs{"port": "8080"}
	si.Build.Error.Code, si.Build.Error.Container.Status = private, private
	*si.Build.Error.Container.ExitCode = 10000
	si.Build.Error.Container.OOMKilled = nil
	si.Build.Worker = &common.StagingWorkerSnapshot{InstanceID: "i-private", Status: common.StagingWorkerStatusRunning}
	got := diagnosis(si, &img)
	if got.Build != (clioutput.ImageBuildDetails{}) || got.ExitCode != "" || got.OOMKilled != "" ||
		got.ContainerStatus != "" || got.Symptom != "The image build failed." || !strings.Contains(got.Blocked, "worker to stop") {
		t.Fatalf("invalid diagnostic facts: %+v", got)
	}
}

func TestFailedAttemptUnclassifiedCodes(t *testing.T) {
	img := build(plan.ImageInference{}, "g6.xlarge")
	si := state.Image{Component: state.ComponentID(img.ID), ModelID: img.ModelID, Build: state.ImageBuild{TaskID: "task", Inputs: Inputs(img, 1)}}
	for _, tc := range []struct{ code, diagnostic, want string }{
		{"image_build.container_exited", "", unclassifiedExit},
		{"image_build.container_startup_failed", "", unclassifiedStartup},
		{"image_build.health_timeout", "", unclassifiedHealth},
		{"image_build.container_exited", "CUDA out of memory", inferencepolicy.CUDAMemory},
		{"image_build.container_exited", "Unsupported model architecture", ""},
		{"", "InsufficientInstanceCapacity", ""},
		{"image_build.failed", "Container creation timed out", ""},
		{"image_build.failed", "AMI failed", ""},
		{"123", "Download error", ""},
	} {
		task := common.StagingTask{ID: "task", Status: common.StagingTaskStatusFailed, Attempt: 1, ImageID: si.ID, ModelID: si.ModelID,
			Destination: common.StagingTaskDestination{AMI: &common.StagingDestinationAMI{Fingerprint: img.Resolved.Fingerprint, InstanceType: img.InstanceType}},
			Error:       &common.StagingError{Code: tc.code, Diagnostics: []string{tc.diagnostic}},
		}
		got := FailedAttempt(si, &task)
		if tc.want == "" && got != nil || tc.want != "" && (got == nil || got.Failure != tc.want) {
			t.Fatalf("%+v: %+v", tc, got)
		}
		task.Status = common.StagingTaskStatusCancelled
		if FailedAttempt(si, &task) != nil {
			t.Fatal("cancelled attempt kept evidence")
		}
	}
}

func unclassifiedRetry(old, next plan.Image) state.Image {
	nextInputs := Inputs(next, 2)
	return state.Image{Component: state.ComponentID(next.ID), ModelID: next.ModelID, Status: state.ImageStatusReady, InstanceType: next.InstanceType,
		Build: state.ImageBuild{Inputs: nextInputs, Status: common.StagingTaskStatusSucceeded,
			Recovery:    &state.ImageBuildRecovery{Failure: unclassifiedExit, Previous: *Inputs(old, 1)},
			Destination: state.ImageDestination{Fingerprint: nextInputs.Fingerprint, AMIID: "ami-private"}}}
}

func TestUnclassifiedContribution(t *testing.T) {
	old := build(plan.ImageInference{RuntimeArgs: map[string]string{"max-model-len": "8192"}}, "g6.xlarge")
	for _, tc := range []struct {
		name, instance, flag string
		settings             plan.ImageInference
	}{
		{"sequences", old.InstanceType, "--runtime-arg max-num-seqs", plan.ImageInference{RuntimeArgs: map[string]string{"max-model-len": "8192", "max-num-seqs": "64"}}},
		{"context", old.InstanceType, "--runtime-arg max-model-len", plan.ImageInference{RuntimeArgs: map[string]string{"max-model-len": "4096"}}},
		{"gpu memory", old.InstanceType, "--runtime-arg gpu-memory-utilization", plan.ImageInference{RuntimeArgs: map[string]string{"max-model-len": "8192", "gpu-memory-utilization": "0.85"}}},
		{"instance", "g6e.2xlarge", "--instance-type", old.Inference},
		{"unchanged", old.InstanceType, "", old.Inference},
		{"reset", old.InstanceType, "", plan.ImageInference{}},
		{"two changes", "g6e.2xlarge", "", plan.ImageInference{RuntimeArgs: map[string]string{"max-model-len": "4096"}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			next := build(tc.settings, tc.instance)
			next.Resolved.Fingerprint = "next"
			si := unclassifiedRetry(old, next)
			f, ok := recovered(next, si)
			if ok != (tc.flag != "") || ok && (!strings.Contains(f.draft(), tc.flag) || f.Mode() != "suggestion") {
				t.Fatalf("unexpected Local recovery %+v", f)
			}
			for _, invalidate := range []func(*state.Image){
				func(s *state.Image) { s.Build.Recovery.Failure = "unknown marker" },
				func(s *state.Image) { s.Build.Recovery.Previous.Attempt = 0 },
				func(s *state.Image) { s.Build.Recovery.Previous.Attempt = 2 },
				func(s *state.Image) { s.Build.Recovery.Previous.Identity = "other" },
				func(s *state.Image) { s.Build.Destination.AMIID = "" },
				func(s *state.Image) { s.Build.Status = common.StagingTaskStatusFailed },
				func(s *state.Image) {
					s.AWS = &state.ImageAWS{DeployJournal: &state.AWSDeployJournal{Operation: state.OperationDelete}}
				},
			} {
				row, recovery := si, *si.Build.Recovery
				row.Build.Recovery = &recovery
				invalidate(&row)
				if _, ok := recovered(next, row); ok {
					t.Fatalf("invalid retry produced a draft: %+v", row.Build)
				}
			}
		})
	}
}

func TestObserveUnclassifiedContribution(t *testing.T) {
	old := build(plan.ImageInference{}, "g6.2xlarge")
	next := build(plan.ImageInference{RuntimeArgs: map[string]string{"gpu-memory-utilization": "0.85"}}, old.InstanceType)
	next.ID, next.Resolved.Fingerprint = "img-ready001", "next"
	row := unclassifiedRetry(old, next)
	other := next
	other.ID = "img-ready002"
	second := unclassifiedRetry(old, other)
	failed := next
	failed.ID = "img-failed01"
	failedRow := unclassifiedRetry(old, failed)
	failedRow.Status, failedRow.Build.Status = state.ImageStatusError, common.StagingTaskStatusFailed
	committed := []state.Image{failedRow, row, second}
	before := append([]state.Image(nil), committed...)
	before[1].Status, before[2].Status = state.ImageStatusBuilding, state.ImageStatusBuilding

	for _, tc := range []struct {
		name                     string
		interactive, tty, accept bool
		cancelled                bool
		wantPrompts, wantWrites  int
	}{
		{"yes", true, true, true, false, 1, 1},
		{"decline", true, true, false, false, 1, 0},
		{"unattended", false, true, true, false, 0, 0},
		{"no tty or CI", true, false, true, false, 0, 0},
		{"cancelled", true, true, true, true, 0, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			t.Setenv("HOME", dir)
			repo := repository.NewWithPaths(filepath.Join(dir, "plan.yaml"), filepath.Join(dir, "state.yaml"))
			if err := repo.WritePlan(plan.Project{ID: "prj-test1234", Network: plan.DefaultNetwork("", 0), Images: []plan.Image{failed, next, other}}); err != nil {
				t.Fatal(err)
			}
			mock := clioutput.NewMockPresenter()
			mock.ConfirmResponse = tc.accept
			ctx, cancel := context.WithCancel(clioutput.WithPresenter(t.Context(), mock))
			defer cancel()
			done := observe(ctx, repo, before, tc.interactive, func() bool { return tc.tty })
			if err := repo.WriteState(state.Project{ID: "prj-test1234", Images: committed}); err != nil {
				t.Fatal(err)
			}
			if tc.cancelled {
				cancel()
			}
			done()
			observe(ctx, repo, committed, true, func() bool { return true })()
			if len(mock.Confirmations) != tc.wantPrompts || len(mock.Writes) != tc.wantWrites {
				t.Fatalf("prompts: %v, output: %v", mock.Confirmations, mock.Writes)
			}
			if tc.wantWrites > 0 {
				for _, unwanted := range []string{"private-org", "private-rev", "sha256:private", "ami-private", next.ID, next.ModelID} {
					if strings.Contains(mock.Writes[0], unwanted) {
						t.Fatalf("contribution leaked %q", unwanted)
					}
				}
				clioutput.AssertGolden(t, "image_contribution", mock.Writes[0])
			}
			if entries, err := List(); err != nil || len(entries) != 1 || !entries[0].Unclassified() {
				t.Fatalf("expected one Local suggestion: %v %v", entries, err)
			}
		})
	}
}

func TestOpaqueRuntimeArgRecoveryPrivacy(t *testing.T) {
	old := build(plan.ImageInference{RuntimeArgs: common.RuntimeArgs{"future": "private-before", "unchanged": "private-other"}}, "g6.xlarge")
	next := build(plan.ImageInference{RuntimeArgs: common.RuntimeArgs{"future": "private-after", "unchanged": "private-other"}}, old.InstanceType)
	next.Resolved.Fingerprint = "changed"
	si := unclassifiedRetry(old, next)
	draft, ok := recovered(next, si)
	if !ok || !strings.Contains(draft.draft(), "--runtime-arg future") {
		t.Fatal("missing one-change draft")
	}
	si.Build.Recovery.Failure = inferencepolicy.KVCache
	fix, ok := recovered(next, si)
	if !ok || fix.Mode() != "suggestion" || len(fix.Inference.RuntimeArgs) != 1 || fix.Inference.RuntimeArgs["future"] != "private-after" {
		t.Fatalf("wrong Local suggestion: %+v", fix)
	}
	for _, text := range []string{draft.draft(), fix.draft(), clioutput.FormatImageDiagnosis(diagnosis(si, &next))} {
		if strings.Contains(text, "private-") {
			t.Fatal("argument value leaked into a shareable preview")
		}
	}
	next.Inference.RuntimeArgs["future"] = "mutated"
	if si.Build.Inputs.RuntimeArgs["future"] != "private-after" {
		t.Fatal("attempt aliases the plan")
	}
}

func TestDiagnosisDetailConsent(t *testing.T) {
	img := build(plan.ImageInference{RuntimeArgs: common.RuntimeArgs{
		"max-model-len": "8192", "enforce-eager": "", "hf-token": "opaque", "config-path": "/home/user/private", "custom": "hf_dontshare",
	}}, "g6.xlarge")
	si := state.Image{Component: state.ComponentID(img.ID), ModelID: img.ModelID, InstanceType: img.InstanceType,
		Build: state.ImageBuild{Inputs: Inputs(img, 1), Destination: state.ImageDestination{Fingerprint: img.Resolved.Fingerprint},
			Error: &common.StagingError{Code: "image_build.container_exited", Diagnostics: []string{
				"RuntimeError: password=do-not-share", "File /private/trace", "\x1b[31mRuntimeError: CUDA graph capture failed\x1b[0m", "RuntimeError: worker shutdown",
			}}}}
	for _, tc := range []struct {
		name        string
		tty, accept bool
	}{
		{"detail", true, true}, {"decline", true, false}, {"redirected", false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			mock := clioutput.NewMockPresenter()
			mock.ConfirmResponse = tc.accept
			if err := writeDiagnosis(clioutput.WithPresenter(t.Context(), mock), si, &img, tc.tty); err != nil {
				t.Fatal(err)
			}
			if (len(mock.Confirmations) == 1) != tc.tty || len(mock.Writes) != 1 {
				t.Fatal(mock.Confirmations)
			}
			got := mock.Writes[0]
			for _, s := range []string{"private-org/model @ private-rev", "--max-model-len 8192", "RuntimeError: CUDA graph capture failed"} {
				if strings.Contains(got, s) != (tc.tty && tc.accept) {
					t.Fatalf("unexpected prefill of %q: %s", s, got)
				}
			}
			for _, s := range []string{"do-not-share", "shutdown", "/private", "/home", "opaque", "hf_dontshare", "\x1b"} {
				if strings.Contains(got, s) {
					t.Fatalf("prompt leaked %q", s)
				}
			}
		})
	}
	img.Resolved.Fingerprint = "stale"
	mock := clioutput.NewMockPresenter()
	mock.ConfirmResponse = true
	if err := writeDiagnosis(clioutput.WithPresenter(t.Context(), mock), si, &img, true); err != nil || strings.Contains(mock.Writes[0], "private-org") {
		t.Fatal("stale model in prompt")
	}
}

func TestErrorExcerptOmissions(t *testing.T) {
	for _, input := range []string{"secret=abc", "Authorization: bearer abc", "token=abcdef", "sk-12345", "hf_personal", "https://example.org", "username@example.org", "123456789012", "i-101010", "arn:aws", "payload: my chat", "/home/user", "hello\x00world", strings.Repeat("z ", 200)} {
		if got := errorExcerpt(&common.StagingError{Diagnostics: []string{"ValueError: " + input}}); got != "" {
			t.Errorf("retained unsafe line %q", got)
		}
	}
}
