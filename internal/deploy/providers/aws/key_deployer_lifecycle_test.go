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

package aws

import (
	"context"
	"errors"
	"lvx-deploy/internal/deploy/deployment"
	"slices"
	"testing"

	"lvx-deploy/internal/types"
	"lvx-deploy/internal/types/state"

	awssdk "github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/secretsmanager"
	smtypes "github.com/aws/aws-sdk-go-v2/service/secretsmanager/types"
)

type lifecycleSecretsManager struct {
	createARN string
	createErr error
	putErr    error
	deleteErr error
}

var _ secretsManagerAPI = (*lifecycleSecretsManager)(nil)

func (f *lifecycleSecretsManager) CreateSecret(context.Context, *secretsmanager.CreateSecretInput, ...func(*secretsmanager.Options)) (*secretsmanager.CreateSecretOutput, error) {
	if f.createErr != nil {
		return nil, f.createErr
	}
	return &secretsmanager.CreateSecretOutput{ARN: awssdk.String(f.createARN)}, nil
}

func (f *lifecycleSecretsManager) PutSecretValue(context.Context, *secretsmanager.PutSecretValueInput, ...func(*secretsmanager.Options)) (*secretsmanager.PutSecretValueOutput, error) {
	if f.putErr != nil {
		return nil, f.putErr
	}
	return &secretsmanager.PutSecretValueOutput{}, nil
}

func (f *lifecycleSecretsManager) DeleteSecret(context.Context, *secretsmanager.DeleteSecretInput, ...func(*secretsmanager.Options)) (*secretsmanager.DeleteSecretOutput, error) {
	if f.deleteErr != nil {
		return nil, f.deleteErr
	}
	return &secretsmanager.DeleteSecretOutput{}, nil
}

func TestKeyDeployer_LifecycleStepOrder(t *testing.T) {
	tests := []struct {
		name      string
		key       types.Key
		operation func(*KeyDeployer) error
		wantSteps []string
	}{
		{
			name: "create",
			key:  lifecycleKey(""),
			operation: func(d *KeyDeployer) error {
				_, err := d.Deploy(context.Background())
				return err
			},
			wantSteps: types.AWSKeyDeployStepOrder,
		},
		{
			name: "rotate",
			key:  lifecycleKey("arn:secret:key-1"),
			operation: func(d *KeyDeployer) error {
				_, err := d.Rotate(context.Background())
				return err
			},
			wantSteps: []string{
				types.StepAWSKeyDeployStart,
				types.StepAWSKeyVerifyEndpoint,
				types.StepAWSKeySecretRotate,
				types.StepAWSKeyDeployComplete,
			},
		},
		{
			name: "delete",
			key:  lifecycleKey("arn:secret:key-1"),
			operation: func(d *KeyDeployer) error {
				return d.Delete(context.Background())
			},
			wantSteps: types.AWSKeyDeleteStepOrder,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			d := lifecycleKeyDeployer(test.key, &lifecycleSecretsManager{createARN: "arn:secret:key-1"})
			var events []deployment.StepEvent
			d.SetDeployStepObserver(func(event deployment.StepEvent) error {
				events = append(events, event)
				return nil
			})
			if err := test.operation(d); err != nil {
				t.Fatal(err)
			}
			var completed []string
			for _, event := range events {
				if event.Status == state.StatusSuccess {
					completed = append(completed, event.StepKey)
				}
			}
			if !slices.Equal(completed, test.wantSteps) {
				t.Fatalf("successful steps = %v, want %v", completed, test.wantSteps)
			}
			if len(events) != 2*len(test.wantSteps) {
				t.Fatalf("events = %d, want %d", len(events), 2*len(test.wantSteps))
			}
		})
	}
}

func TestKeyDeployer_RotateFailureThenRetry(t *testing.T) {
	secretClient := &lifecycleSecretsManager{putErr: errors.New("temporary Secrets Manager failure")}
	d := lifecycleKeyDeployer(lifecycleKey("arn:secret:key-1"), secretClient)
	if _, err := d.Rotate(context.Background()); err == nil {
		t.Fatal("expected rotate failure")
	}

	secretClient.putErr = nil
	if _, err := d.Rotate(context.Background()); err != nil {
		t.Fatalf("rotate retry: %v", err)
	}
}

func TestKeyDeployer_DeleteAlreadyMissingIsIdempotent(t *testing.T) {
	secretClient := &lifecycleSecretsManager{
		deleteErr: &smtypes.ResourceNotFoundException{Message: awssdk.String("already absent")},
	}
	d := lifecycleKeyDeployer(lifecycleKey("arn:secret:key-1"), secretClient)
	if err := d.Delete(context.Background()); err != nil {
		t.Fatalf("missing key secret should converge: %v", err)
	}
}

func lifecycleKey(secretARN string) types.Key {
	key := types.Key{
		ID:   "key-1",
		Plan: types.KeyConfig{Name: "client", EndpointID: "ept-1"},
	}
	if secretARN != "" {
		key.State = state.Key{
			Status: state.KeyStatusActive,
			AWS:    &state.KeyAWS{SecretARN: secretARN},
		}
	}
	return key
}

func lifecycleKeyDeployer(key types.Key, secretClient secretsManagerAPI) *KeyDeployer {
	provider := &Provider{project: &types.Project{ID: "prj-1"}}
	d := NewKeyDeployer(provider, key)
	d.secretClient = secretClient
	d.findEndpoint = func(endpointID string) (types.Endpoint, bool) {
		if endpointID != "ept-1" {
			return types.Endpoint{}, false
		}
		return types.Endpoint{ID: endpointID, State: state.Endpoint{Status: state.EndpointStatusActive}}, true
	}
	return d
}

func TestKeyDescriptorBindings(t *testing.T) {
	d := &KeyDeployer{}
	for _, sequence := range []types.StepSequence{types.StepSequenceDeploy, types.StepSequenceRotate, types.StepSequenceDelete} {
		if err := validateKeyBindings(d.bindSteps(sequence)); err != nil {
			t.Fatal(err)
		}
	}
	if err := validateKeyBindings([]keyDeployStep{{key: "missing"}}); err == nil {
		t.Fatal("missing key binding accepted")
	}
}
