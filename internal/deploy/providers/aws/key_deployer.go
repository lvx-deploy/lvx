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
	"fmt"
	"lvx-deploy/internal/deploy/deployment"
	"time"

	"lvx-deploy/internal/deploy"
	"lvx-deploy/internal/types"
	"lvx-deploy/internal/types/state"

	"github.com/aws/aws-sdk-go-v2/service/secretsmanager"
)

type keyDeployStep struct {
	key  string
	name string
	fn   func(context.Context) error
}

// KeyDeployer orchestrates AWS API key deployment (Secrets Manager only).
type KeyDeployer struct {
	operation    string
	provider     *Provider
	key          types.Key
	stepObserver deploy.KeyDeployStepObserver
	findEndpoint func(string) (types.Endpoint, bool)
	secretClient secretsManagerAPI

	secretARN string
	token     string
}

// NewKeyDeployer creates a new AWS key deployer.
func NewKeyDeployer(provider *Provider, key types.Key) *KeyDeployer {
	d := &KeyDeployer{
		provider: provider,
		key:      key,
	}
	d.findEndpoint = d.defaultFindEndpoint
	return d
}

// SetDeployStepObserver registers a callback for step transitions.
func (d *KeyDeployer) SetDeployStepObserver(observer deploy.KeyDeployStepObserver) {
	d.stepObserver = observer
}

// Deploy creates or updates the Secrets Manager secret for an API key.
func (d *KeyDeployer) Deploy(ctx context.Context) (*deploy.KeyDeployment, error) {
	d.operation = string(d.key.OnDeploy)
	if d.operation == "" {
		d.operation = "DEPLOY"
	}
	steps := d.bindSteps(types.StepSequenceDeploy)
	if err := validateKeyBindings(steps); err != nil {
		return nil, err
	}
	for _, step := range steps {
		if err := d.emitStepEvent(step.key, step.name, state.StatusRunning, ""); err != nil {
			return nil, fmt.Errorf("failed to emit running step event for %s: %w", step.key, err)
		}
		if err := step.fn(ctx); err != nil {
			if observerErr := d.emitStepEvent(step.key, step.name, state.StatusFailed, err.Error()); observerErr != nil {
				return nil, fmt.Errorf("failed to emit failed step event for %s: %w", step.key, observerErr)
			}
			return nil, &deploy.StepError{StepKey: step.key, Err: fmt.Errorf("%s failed: %w", step.name, err)}
		}
		if err := d.emitStepEvent(step.key, step.name, state.StatusSuccess, ""); err != nil {
			return nil, fmt.Errorf("failed to emit success step event for %s: %w", step.key, err)
		}
	}

	return &deploy.KeyDeployment{
		SecretARN: d.secretARN,
		Token:     d.token,
	}, nil
}

// Rotate replaces the Secrets Manager secret value for an existing API key.
func (d *KeyDeployer) Rotate(ctx context.Context) (*deploy.KeyDeployment, error) {
	d.operation = "ROTATE"
	steps := d.bindSteps(types.StepSequenceRotate)
	if err := validateKeyBindings(steps); err != nil {
		return nil, err
	}
	for _, step := range steps {
		if err := d.emitStepEvent(step.key, step.name, state.StatusRunning, ""); err != nil {
			return nil, fmt.Errorf("failed to emit running step event for %s: %w", step.key, err)
		}
		if err := step.fn(ctx); err != nil {
			if observerErr := d.emitStepEvent(step.key, step.name, state.StatusFailed, err.Error()); observerErr != nil {
				return nil, fmt.Errorf("failed to emit failed step event for %s: %w", step.key, observerErr)
			}
			return nil, &deploy.StepError{StepKey: step.key, Err: fmt.Errorf("%s failed: %w", step.name, err)}
		}
		if err := d.emitStepEvent(step.key, step.name, state.StatusSuccess, ""); err != nil {
			return nil, fmt.Errorf("failed to emit success step event for %s: %w", step.key, err)
		}
	}

	return &deploy.KeyDeployment{
		SecretARN: d.secretARN,
		Token:     d.token,
	}, nil
}

// Delete removes the Secrets Manager secret for an API key.
func (d *KeyDeployer) Delete(ctx context.Context) error {
	d.operation = "DELETE"
	steps := d.bindSteps(types.StepSequenceDelete)
	if err := validateKeyBindings(steps); err != nil {
		return err
	}
	for _, step := range steps {
		if err := d.emitStepEvent(step.key, step.name, state.StatusRunning, ""); err != nil {
			return fmt.Errorf("failed to emit running step event for %s: %w", step.key, err)
		}
		if err := step.fn(ctx); err != nil {
			if observerErr := d.emitStepEvent(step.key, step.name, state.StatusFailed, err.Error()); observerErr != nil {
				return fmt.Errorf("failed to emit failed step event for %s: %w", step.key, observerErr)
			}
			return &deploy.StepError{StepKey: step.key, Err: fmt.Errorf("%s failed: %w", step.name, err)}
		}
		if err := d.emitStepEvent(step.key, step.name, state.StatusSuccess, ""); err != nil {
			return fmt.Errorf("failed to emit success step event for %s: %w", step.key, err)
		}
	}
	return nil
}

func (d *KeyDeployer) bindSteps(sequence types.StepSequence) []keyDeployStep {
	bindings := map[string]func(context.Context) error{
		types.StepAWSKeyVerifyEndpoint: d.verifyEndpoint,
		types.StepAWSKeySecretEnsure:   d.ensureSecret,
		types.StepAWSKeySecretRotate:   d.ensureSecret,
		types.StepAWSKeySecretDelete:   d.deleteSecret,
	}
	var steps []keyDeployStep
	for _, descriptor := range types.KeySteps.Steps(sequence) {
		fn := bindings[descriptor.Key]
		// Keys historically journal both running and success on lifecycle markers.
		if descriptor.Phase == types.StepPhaseLifecycle {
			fn = func(context.Context) error { return nil }
		}
		steps = append(steps, keyDeployStep{key: descriptor.Key, name: descriptor.Name, fn: fn})
	}
	return steps
}

func (d *KeyDeployer) defaultFindEndpoint(endpointID string) (types.Endpoint, bool) {
	if d.provider == nil || d.provider.project == nil {
		return types.Endpoint{}, false
	}
	for _, ept := range d.provider.project.Endpoints {
		if ept.ID == endpointID {
			return ept, true
		}
	}
	return types.Endpoint{}, false
}

func (d *KeyDeployer) verifyEndpoint(_ context.Context) error {
	endpoint, ok := d.findEndpoint(d.key.Plan.EndpointID)
	if !ok {
		return fmt.Errorf("linked endpoint %q not found in project", d.key.Plan.EndpointID)
	}
	if endpoint.State.Status != state.EndpointStatusActive {
		return fmt.Errorf("linked endpoint %q is not ACTIVE (status: %s)", endpoint.DisplayName(), endpoint.State.Status)
	}
	return nil
}

func (d *KeyDeployer) ensureSecret(ctx context.Context) error {
	token, err := generateAPIKeyToken()
	if err != nil {
		return err
	}

	smClient := d.secretsManagerClient()
	existingARN := keySecretARNFromState(d.key.State)

	arn, _, err := ensureKeySecret(
		ctx,
		smClient,
		d.provider.project.ID,
		d.key.ID,
		d.key.Plan.EndpointID,
		token,
		existingARN,
	)
	if err != nil {
		return err
	}

	d.secretARN = arn
	d.token = token
	return nil
}

func (d *KeyDeployer) deleteSecret(ctx context.Context) error {
	smClient := d.secretsManagerClient()
	return deleteKeySecret(ctx, smClient, keySecretARNFromState(d.key.State))
}

func (d *KeyDeployer) secretsManagerClient() secretsManagerAPI {
	if d.secretClient != nil {
		return d.secretClient
	}
	return secretsmanager.NewFromConfig(d.provider.config)
}

func (d *KeyDeployer) emitStepEvent(stepKey, stepName string, status state.Status, errMsg string) error {
	if d.stepObserver == nil {
		return nil
	}
	return d.stepObserver(deployment.StepEvent{
		Component: "key", ComponentID: d.key.ID, Operation: d.operation,
		StepKey:   stepKey,
		StepName:  stepName,
		Status:    status,
		Error:     errMsg,
		Timestamp: time.Now().UTC().Format(time.RFC3339),
	})
}

func validateKeyBindings(steps []keyDeployStep) error {
	for _, step := range steps {
		if step.fn == nil {
			return fmt.Errorf("missing execute binding for key step %s", step.key)
		}
	}
	return nil
}
