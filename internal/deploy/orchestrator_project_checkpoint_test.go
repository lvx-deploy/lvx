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

package deploy

import (
	"context"
	"errors"
	"lvx-deploy/internal/deploy/deployment"
	"os"
	"strings"
	"testing"

	"lvx-deploy/internal/repository"
	"lvx-deploy/internal/types"
	"lvx-deploy/internal/types/common"
	"lvx-deploy/internal/types/state"
)

type shellCheckpointProvider struct {
	projectCascadeTestProvider
	interruption error
	sgDeletes    int
	invocations  int
	afterEvent   func(deployment.StepEvent)
	onStart      func(*state.Project)
}

func (p *shellCheckpointProvider) DeleteProjectShell(ctx context.Context, sp *state.Project, observer ProjectShellDeleteStepObserver) error {
	p.invocations++
	if p.onStart != nil {
		p.onStart(sp)
	}
	emit := func(key string, status state.Status, cause error) error {
		event := deployment.StepEvent{StepKey: key, StepName: types.ProjectStepDisplayName[key], Status: status}
		if cause != nil {
			event.Error = cause.Error()
		}
		if err := observer(event); err != nil {
			return err
		}
		if p.afterEvent != nil {
			p.afterEvent(event)
		}
		return nil
	}
	if p.sgDeletes == 0 {
		if err := emit(types.StepAWSProjectWorkerSGDelete, state.StatusRunning, nil); err != nil {
			return err
		}
		p.sgDeletes++
		sp.Provider.AWS.ModelWorkerInfra.SGID = ""
		sp.Provider.AWS.ImageBuildWorkerInfra.SGID = ""
		if err := emit(types.StepAWSProjectWorkerSGDelete, state.StatusSuccess, nil); err != nil {
			return err
		}
	} else {
		// Model the provider's audit/idempotency path on a fresh invocation.
		if err := emit(types.StepAWSProjectWorkerSGDelete, state.StatusSkipped, nil); err != nil {
			return err
		}
	}
	if err := emit(types.StepAWSProjectWorkerIAMDelete, state.StatusRunning, nil); err != nil {
		return err
	}
	if p.interruption != nil {
		if !errors.Is(p.interruption, context.Canceled) {
			if err := emit(types.StepAWSProjectWorkerIAMDelete, state.StatusFailed, p.interruption); err != nil {
				return err
			}
		}
		return p.interruption
	}
	if err := emit(types.StepAWSProjectWorkerIAMDelete, state.StatusSuccess, nil); err != nil {
		return err
	}
	return p.projectCascadeTestProvider.DeleteProjectShell(ctx, sp, observer)
}

func TestProjectShellCheckpointSurvivesInterruptionAndReload(t *testing.T) {
	for _, cause := range []error{errors.New("injected IAM delete failure"), context.Canceled} {
		t.Run(cause.Error(), func(t *testing.T) {
			t.Chdir(t.TempDir())
			writeProjectCascadeFixture(t)
			repo := repository.New()
			provider := &shellCheckpointProvider{interruption: cause}
			first := readKeyAuthReconcileOrchestrator(t, repo, provider)
			first.KeepLocal = true
			provider.onStart = func(_ *state.Project) {
				disk, err := repo.ReadState()
				if err != nil {
					t.Fatal(err)
				}
				j := disk.Provider.AWS.Storage.DeployJournal
				if j == nil || j.Status != state.StatusRunning {
					t.Fatalf("shell started without a durable running journal: %+v", j)
				}
			}
			provider.afterEvent = func(event deployment.StepEvent) {
				disk, err := repo.ReadState()
				if err != nil {
					t.Fatal(err)
				}
				j := disk.Provider.AWS.Storage.DeployJournal
				if j == nil || j.CurrentStep != event.StepKey || j.Steps[event.StepKey].Status != event.Status {
					t.Fatalf("event not checkpointed before next cloud step: event=%+v journal=%+v", event, j)
				}
				if event.StepKey == types.StepAWSProjectWorkerSGDelete && event.Status == state.StatusSuccess {
					if j.Status != state.StatusRunning || disk.Provider.AWS.ModelWorkerInfra.SGID != "" {
						t.Fatalf("intermediate success lost active journal/resource changes: %+v", disk.Provider.AWS)
					}
				}
			}
			if err := first.DeployPlan(context.Background()); !errors.Is(err, cause) {
				t.Fatalf("interruption=%v, want %v", err, cause)
			}
			disk, desired, err := repo.ReadBothProjects()
			if err != nil {
				t.Fatal(err)
			}
			j := disk.Provider.AWS.Storage.DeployJournal
			wantStatus := state.StatusFailed
			if errors.Is(cause, context.Canceled) {
				wantStatus = state.StatusRunning
			}
			if j == nil || j.Status != wantStatus || j.Steps[types.StepAWSProjectWorkerSGDelete].Status != state.StatusSuccess {
				t.Fatalf("lost interrupted journal: %+v", j)
			}
			if disk.Provider.AWS.Storage.BucketName != "lvx-project-bucket" || disk.Provider.AWS.ModelWorkerInfra.IAMRoleName != "model-worker" || desired.OnDeploy != common.ActionDelete {
				t.Fatalf("lost remaining handles or delete intent: state=%+v plan=%+v", disk.Provider.AWS, desired)
			}
			provider.interruption = nil
			provider.afterEvent = func(event deployment.StepEvent) {
				if event.StepKey == types.StepAWSProjectWorkerSGDelete {
					disk, err := repo.ReadState()
					if err != nil {
						t.Fatal(err)
					}
					if disk.Provider.AWS.Storage.DeployJournal.Steps[event.StepKey].Status != state.StatusSuccess {
						t.Fatal("audit skip replaced the completed step evidence")
					}
				}
			}
			provider.onStart = func(sp *state.Project) {
				j := sp.Provider.AWS.Storage.DeployJournal
				wantAttempt := 1
				if wantStatus == state.StatusFailed {
					wantAttempt = 2
				}
				if j == nil || j.Attempt != wantAttempt || j.Steps[types.StepAWSProjectWorkerSGDelete].Status != state.StatusSuccess {
					t.Fatalf("retry reset completed evidence/attempt: %+v", j)
				}
			}
			resumed := readKeyAuthReconcileOrchestrator(t, repo, provider)
			resumed.KeepLocal = true
			if err := resumed.DeployPlan(context.Background()); err != nil {
				t.Fatal(err)
			}
			disk, desired, err = repo.ReadBothProjects()
			if err != nil {
				t.Fatal(err)
			}
			if provider.sgDeletes != 1 || provider.invocations != 2 || disk.Provider.AWS.Storage.BucketName != "" || disk.Provider.AWS.Storage.DeployJournal != nil || desired.OnDeploy != "" {
				t.Fatalf("retry did not settle cleanly: deletes=%d invocations=%d state=%+v plan=%+v", provider.sgDeletes, provider.invocations, disk.Provider.AWS, desired)
			}
		})
	}
}

func TestProjectShellStopsWhenInitialCheckpointFails(t *testing.T) {
	t.Chdir(t.TempDir())
	writeProjectCascadeFixture(t)
	repo := repository.New()
	provider := &shellCheckpointProvider{}
	o := readKeyAuthReconcileOrchestrator(t, repo, provider)
	if err := os.Remove(repo.GetStatePath()); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(repo.GetStatePath(), 0700); err != nil {
		t.Fatal(err)
	}
	// Call the shell phase directly so its checkpoint, rather than an earlier
	// DeployPlan save, is the write that fails.
	err := o.deleteProjectShell(context.Background())
	if err == nil || !strings.Contains(err.Error(), "checkpoint") || provider.invocations != 0 {
		t.Fatalf("cloud work ran without checkpoint: err=%v invocations=%d", err, provider.invocations)
	}
}

func TestProjectShellStopsWhenStepCheckpointFails(t *testing.T) {
	t.Chdir(t.TempDir())
	writeProjectCascadeFixture(t)
	repo := repository.New()
	provider := &shellCheckpointProvider{}
	o := readKeyAuthReconcileOrchestrator(t, repo, provider)
	backup := repo.GetStatePath() + ".saved"
	provider.afterEvent = func(event deployment.StepEvent) {
		if event.StepKey != types.StepAWSProjectWorkerSGDelete || event.Status != state.StatusSuccess {
			return
		}
		if err := os.Rename(repo.GetStatePath(), backup); err != nil {
			t.Fatal(err)
		}
		if err := os.Mkdir(repo.GetStatePath(), 0700); err != nil {
			t.Fatal(err)
		}
	}
	err := o.deleteProjectShell(context.Background())
	if err == nil || !strings.Contains(err.Error(), "checkpoint project shell step "+types.StepAWSProjectWorkerIAMDelete) {
		t.Fatalf("expected next-step checkpoint failure, got %v", err)
	}
	if o.Project.OnDeploy != common.ActionDelete || provider.sgDeletes != 1 || len(provider.calls) != 0 {
		t.Fatalf("shell continued or cleared intent after save failure: provider=%+v", provider)
	}
	if err := os.Remove(repo.GetStatePath()); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(backup, repo.GetStatePath()); err != nil {
		t.Fatal(err)
	}
	provider.afterEvent = nil
	resumed := readKeyAuthReconcileOrchestrator(t, repo, provider)
	resumed.KeepLocal = true
	if err := resumed.DeployPlan(context.Background()); err != nil {
		t.Fatal(err)
	}
	if provider.sgDeletes != 1 {
		t.Fatal("retry repeated the completed cloud deletion")
	}
}
