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

package repository

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"lvx-deploy/internal/types/common"
	"lvx-deploy/internal/types/plan"
	"lvx-deploy/internal/types/state"
)

type checkpointFaultRepository struct {
	Repository
	stage string
	cause error
}

func (r checkpointFaultRepository) WriteState(p state.Project) error {
	if r.stage == "before-state" {
		return r.cause
	}
	if err := r.Repository.WriteState(p); err != nil {
		return err
	}
	if r.stage == "after-state" {
		return r.cause
	}
	return nil
}
func (r checkpointFaultRepository) WritePlan(p plan.Project) error {
	if r.stage == "before-plan" {
		return r.cause
	}
	if err := r.Repository.WritePlan(p); err != nil {
		return err
	}
	if r.stage == "after-plan" {
		return r.cause
	}
	return nil
}

func checkpointFixture(t *testing.T, dir string) (*ProjectRepository, plan.Project, state.Project) {
	t.Helper()
	repo := mutationTestRepo(dir)
	desired := plan.Project{ID: "prj-test1234", Name: "original", Network: plan.DefaultNetwork("", 0), Models: []plan.Model{{Component: plan.Component{ID: "mdl-ready001", OnDeploy: common.ActionCreate}}}, Images: []plan.Image{{Component: plan.Component{ID: "img-ready001", OnDeploy: common.ActionCreate}, Resolved: &plan.ImageResolution{Fingerprint: "build-1"}}}}
	if err := repo.WritePlan(desired); err != nil {
		t.Fatal(err)
	}
	if err := repo.WriteState(state.Project{ID: desired.ID}); err != nil {
		t.Fatal(err)
	}
	desired.Models[0].OnDeploy = ""
	desired.Images[0].OnDeploy = ""
	desired.Name = "prepared"
	observed := state.Project{ID: desired.ID, Name: "prepared", Models: []state.Model{{Component: state.ComponentID("mdl-ready001"), Status: state.ModelStatusReady}}, Images: []state.Image{{Component: state.ComponentID("img-ready001"), Status: state.ImageStatusReady, Build: state.ImageBuild{Destination: state.ImageDestination{Fingerprint: "build-1", AMIID: "ami-ready"}}}}}
	return repo, desired, observed
}

func TestCheckpointRecoversInterruptedFileBoundaries(t *testing.T) {
	for _, stage := range []string{"before-state", "after-state", "before-plan", "after-plan", "deferred"} {
		t.Run(stage, func(t *testing.T) {
			repo, desired, observed := checkpointFixture(t, t.TempDir())
			cause := errors.New("injected " + stage)
			fault := checkpointFaultRepository{repo, stage, cause}
			err := Checkpoint(fault, observed, &desired, stage != "deferred")
			if stage != "deferred" && !errors.Is(err, cause) {
				t.Fatalf("save error=%v", err)
			}
			if stage == "deferred" && err != nil {
				t.Fatal(err)
			}
			path, err := receiptPath(repo)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := os.Stat(path); err != nil {
				t.Fatalf("recovery receipt missing: %v", err)
			}
			// Reads alone do not recover or rewrite either file.
			before, err := os.ReadFile(repo.GetPlanPath())
			if err != nil {
				t.Fatal(err)
			}
			if _, _, err := repo.ReadBothProjects(); err != nil {
				t.Fatal(err)
			}
			after, err := os.ReadFile(repo.GetPlanPath())
			if err != nil {
				t.Fatal(err)
			}
			if string(before) != string(after) {
				t.Fatal("read-only repository operation recovered a save")
			}
			_, release, err := BeginMutation(context.Background(), repo)
			if err != nil {
				t.Fatal(err)
			}
			if err := release(); err != nil {
				t.Fatal(err)
			}
			gotState, gotPlan, err := repo.ReadBothProjects()
			if err != nil {
				t.Fatal(err)
			}
			if stage == "before-state" {
				if gotPlan.Models[0].OnDeploy != common.ActionCreate || len(gotState.Models) != 0 {
					t.Fatal("failed state replacement cleared pending intent")
				}
				if err := Checkpoint(repo, observed, &desired, true); err != nil {
					t.Fatal(err)
				}
			} else if gotPlan.Name != "prepared" || gotPlan.Models[0].OnDeploy != "" || gotPlan.Images[0].OnDeploy != "" || gotState.Images[0].Build.Destination.AMIID != "ami-ready" {
				t.Fatalf("lost completed assets or intent cleanup: plan=%+v state=%+v", gotPlan, gotState)
			}
			if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("receipt not cleaned: %v", err)
			}
		})
	}
}

func TestCheckpointRecoveryRejectsIndependentEdits(t *testing.T) {
	for _, target := range []string{"plan", "state", "receipt"} {
		t.Run(target, func(t *testing.T) {
			repo, desired, observed := checkpointFixture(t, t.TempDir())
			if err := Checkpoint(repo, observed, &desired, false); err != nil {
				t.Fatal(err)
			}
			path := repo.GetPlanPath()
			if target == "state" {
				path = repo.GetStatePath()
			}
			if target == "receipt" {
				var err error
				path, err = receiptPath(repo)
				if err != nil {
					t.Fatal(err)
				}
			}
			original, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			changed := append([]byte(nil), original...)
			if target == "receipt" {
				changed = []byte(strings.Replace(string(original), "name: prepared", "name: tampered", 1))
			} else {
				changed = append(changed, []byte("\n# independently edited\n")...)
			}
			if err := os.WriteFile(path, changed, 0600); err != nil {
				t.Fatal(err)
			}
			if _, _, err := BeginMutation(context.Background(), repo); err == nil || errors.Is(err, ErrProjectLocked) {
				t.Fatalf("conflicting recovery=%v", err)
			}
			got, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			if string(got) != string(changed) {
				t.Fatal("recovery overwrote independent edits")
			}
			if err := os.WriteFile(path, original, 0600); err != nil {
				t.Fatal(err)
			}
			// A failed recovery must release the lock as well as preserve the files.
			_, release, err := BeginMutation(context.Background(), repo)
			if err != nil {
				t.Fatal(err)
			}
			if err := release(); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestCheckpointExitChild(t *testing.T) {
	dir := os.Getenv("LVX_TEST_CHECKPOINT_DIR")
	if dir == "" {
		return
	}
	repo, desired, observed := checkpointFixture(t, dir)
	_, _, err := BeginMutation(context.Background(), repo)
	if err != nil {
		t.Fatal(err)
	}
	if err := Checkpoint(repo, observed, &desired, false); err != nil {
		t.Fatal(err)
	}
	os.Exit(0) // Deliberately skip deferred lock/receipt cleanup.
}

func TestCheckpointRecoveryAfterProcessExit(t *testing.T) {
	dir := t.TempDir()
	child := exec.Command(os.Args[0], "-test.run=^TestCheckpointExitChild$")
	child.Env = append(os.Environ(), "LVX_TEST_CHECKPOINT_DIR="+dir)
	if out, err := child.CombinedOutput(); err != nil {
		t.Fatalf("checkpoint child: %v %s", err, out)
	}
	repo := mutationTestRepo(dir)
	_, release, err := BeginMutation(context.Background(), repo)
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	got, err := repo.ReadPlan()
	if err != nil {
		t.Fatal(err)
	}
	if got.Models[0].OnDeploy != "" || got.Images[0].OnDeploy != "" {
		t.Fatal("process exit lost the prepared intent cleanup")
	}
	if _, err := os.Stat(filepath.Join(dir, ".lvx-deploy", checkpointFile)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("receipt cleanup=%v", err)
	}
}
