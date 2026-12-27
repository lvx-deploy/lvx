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
	"lvx-deploy/internal/types"
	"lvx-deploy/internal/types/common"
	"lvx-deploy/internal/types/state"
)

type recordingObservedKeyProvider struct {
	stubCloudProvider
	got types.Key
	err error
}

func (p *recordingObservedKeyProvider) DeployKey(_ context.Context, key types.Key, _ KeyDeployStepObserver) (*KeyDeployment, error) {
	p.got = key
	return nil, p.err
}
func (p *recordingObservedKeyProvider) RotateKey(_ context.Context, key types.Key, _ KeyDeployStepObserver) (*KeyDeployment, error) {
	p.got = key
	return nil, p.err
}
func (p *recordingObservedKeyProvider) DeleteKey(_ context.Context, key types.Key, _ KeyDeployStepObserver) error {
	p.got = key
	return p.err
}

func TestKeyProviderReceivesObservedSecret(t *testing.T) {
	for _, action := range []common.Action{common.ActionCreate, common.ActionRotate, common.ActionDelete} {
		t.Run(string(action), func(t *testing.T) {
			t.Chdir(t.TempDir())
			repo := repository.New()
			writeKeyAuthReconcileFixture(t, repo, action)
			cause := errors.New("provider failure")
			provider := &recordingObservedKeyProvider{err: cause}
			o := readKeyAuthReconcileOrchestrator(t, repo, provider)
			if len(o.StateProject.Keys) == 0 {
				observed := o.Project.Keys[0]
				observed.State.AWS = &state.KeyAWS{}
				observed.State.ID = observed.ID
				o.StateProject.Keys = append(o.StateProject.Keys, observed.State)
			}
			o.Project.Keys[0].State.AWS = &state.KeyAWS{SecretARN: "arn:stale"}
			o.StateProject.Keys[0].AWS.SecretARN = "arn:current"
			key := o.Project.Keys[0]
			var err error
			switch action {
			case common.ActionCreate:
				err = o.deployOneKey(context.Background(), provider, 0, key)
			case common.ActionRotate:
				err = o.rotateOneKey(context.Background(), provider, 0, key)
			case common.ActionDelete:
				err = o.deleteOneKey(context.Background(), provider, 0, key)
			}
			if !errors.Is(err, cause) {
				t.Fatalf("operation error = %v", err)
			}
			if provider.got.State.AWS == nil || provider.got.State.AWS.SecretARN != "arn:current" {
				t.Fatalf("provider received stale key state: %+v", provider.got.State.AWS)
			}
		})
	}
}

func TestKeyFailureRetainsCheckpointError(t *testing.T) {
	t.Chdir(t.TempDir())
	disk := repository.New()
	writeKeyAuthReconcileFixture(t, disk, common.ActionRotate)
	operationErr := errors.New("rotation failed")
	checkpointErr := errors.New("state write failed")
	provider := &recordingObservedKeyProvider{err: operationErr}
	o := readKeyAuthReconcileOrchestrator(t, disk, provider)
	repo := &failingSecondStateWrite{Repository: disk, err: checkpointErr}
	WithRepository(repo)(o)
	err := o.rotateOneKey(context.Background(), provider, 0, o.Project.Keys[0])
	if !errors.Is(err, operationErr) || !errors.Is(err, checkpointErr) {
		t.Fatalf("expected rotation and checkpoint errors, got %v", err)
	}
	if len(repo.observed.Keys) != 1 || repo.observed.Keys[0].AWS == nil || repo.observed.Keys[0].AWS.DeployJournal == nil || repo.observed.Keys[0].AWS.DeployJournal.Status != state.StatusFailed {
		t.Fatalf("failure journal was not included in checkpoint: %+v", repo.observed.Keys)
	}
}
