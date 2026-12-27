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
	"testing"

	"lvx-deploy/internal/repository"
	"lvx-deploy/internal/types/common"
	"lvx-deploy/internal/types/plan"
	"lvx-deploy/internal/types/state"
)

type interruptedPlanRepository struct {
	repository.Repository
	cause error
}

func (r *interruptedPlanRepository) WritePlan(p plan.Project) error {
	observed, err := r.ReadState()
	if err != nil {
		return err
	}
	if r.cause != nil && len(observed.Keys) > 0 && observed.Keys[0].AWS != nil && observed.Keys[0].AWS.SecretRevision == 2 {
		return r.cause
	}
	return r.Repository.WritePlan(p)
}

func TestSaveProjects_RotationSurvivesPlanSaveFailure(t *testing.T) {
	t.Chdir(t.TempDir())
	disk := repository.New()
	writeKeyAuthReconcileFixture(t, disk, common.ActionRotate)
	cause := errors.New("injected plan replacement failure")
	injected := &interruptedPlanRepository{Repository: disk, cause: cause}
	provider := &keyAuthReconcileProvider{}
	first := readKeyAuthReconcileOrchestrator(t, disk, provider)
	WithRepository(injected)(first)
	if err := first.DeployPlan(context.Background()); !errors.Is(err, cause) {
		t.Fatalf("deploy error=%v", err)
	}
	observed, desired, err := disk.ReadBothProjects()
	if err != nil {
		t.Fatal(err)
	}
	if observed.Keys[0].AWS.DeployJournal == nil || len(observed.Keys[0].AWS.DeployJournal.Steps) != 0 || observed.Keys[0].AWS.DeployJournal.Status != state.StatusSuccess {
		t.Fatal("expected a compacted successful rotation journal")
	}
	if observed.Keys[0].AWS.SecretRevision != 2 || observed.Keys[0].AWS.SecretARN != "arn:secret:key-1" || desired.Keys[0].OnDeploy != common.ActionRotate {
		t.Fatal("expected new state and old plan after failed plan publication")
	}
	// A fresh mutation session must recover before reading or applying intent.
	_, release, err := repository.BeginMutation(context.Background(), disk)
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	retry := readKeyAuthReconcileOrchestrator(t, disk, provider)
	if err := retry.DeployPlan(context.Background()); err != nil {
		t.Fatal(err)
	}
	if provider.rotateCalls != 1 {
		t.Fatalf("completed rotation repeated %d times after reload", provider.rotateCalls)
	}
	// A new explicit request after recovery must still rotate normally.
	_, fresh, err := disk.ReadBothProjects()
	if err != nil {
		t.Fatal(err)
	}
	fresh.Keys[0].OnDeploy = common.ActionRotate
	if err := disk.WritePlan(fresh); err != nil {
		t.Fatal(err)
	}
	next := readKeyAuthReconcileOrchestrator(t, disk, provider)
	if err := next.DeployPlan(context.Background()); err != nil {
		t.Fatal(err)
	}
	if provider.rotateCalls != 2 {
		t.Fatal("recovery suppressed a new rotation request")
	}
}
