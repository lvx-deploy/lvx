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

package model

import (
	"context"
	"fmt"
	"lvx-deploy/internal/deploy/deployment"
	"time"

	"lvx-deploy/internal/defaults"
	"lvx-deploy/internal/types"
	"lvx-deploy/internal/types/state"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/s3"
)

// Provider exposes the AWS operations needed for model delete.
type Provider interface {
	Region() string
	ModelS3(region string) (S3ListAPI, error)
	DeleteModelArtifacts(ctx context.Context, bucket, modelID string) error
}

// S3ListAPI reads model artifact prefixes for idempotent deletion.
type S3ListAPI interface {
	ListObjectsV2(context.Context, *s3.ListObjectsV2Input, ...func(*s3.Options)) (*s3.ListObjectsV2Output, error)
}

// DeleteStepObserver receives delete step transitions.
type DeleteStepObserver func(event deployment.StepEvent) error

type deleteStep struct {
	key   string
	name  string
	fn    func(context.Context) error
	ready func(context.Context) (bool, string)
}

// DeleteDeployer removes S3 artifacts for a staged model.
type DeleteDeployer struct {
	provider     Provider
	model        state.Model
	bucket       string
	stepObserver DeleteStepObserver
	s3Client     S3ListAPI
	s3Region     string
}

// NewDeleteDeployer creates a delete deployer for the given model state entry.
func NewDeleteDeployer(provider Provider, model state.Model, bucket string) *DeleteDeployer {
	return &DeleteDeployer{
		provider: provider,
		model:    model,
		bucket:   bucket,
	}
}

// SetDeleteStepObserver registers a callback for step transitions.
func (d *DeleteDeployer) SetDeleteStepObserver(observer DeleteStepObserver) {
	d.stepObserver = observer
}

// Delete removes the model S3 prefix and staging queue entry. Idempotent when already gone.
func (d *DeleteDeployer) Delete(ctx context.Context) error {
	if err := d.emitStepEvent(ctx, types.StepAWSModelDeleteStart, types.ModelStepDisplayName[types.StepAWSModelDeleteStart], state.StatusRunning, "", ""); err != nil {
		return err
	}

	steps := d.deleteSteps()
	for _, step := range steps {
		if step.fn == nil || step.ready == nil {
			return fmt.Errorf("missing execute/readiness binding for model step %s", step.key)
		}
	}
	for _, step := range steps {
		if skip, reason := step.ready(ctx); skip {
			if err := d.emitStepEvent(ctx, step.key, step.name, state.StatusSkipped, reason, ""); err != nil {
				return fmt.Errorf("failed to emit skipped step event for %s: %w", step.key, err)
			}
			continue
		}

		if err := d.emitStepEvent(ctx, step.key, step.name, state.StatusRunning, "", ""); err != nil {
			return fmt.Errorf("failed to emit running step event for %s: %w", step.key, err)
		}

		if err := step.fn(ctx); err != nil {
			if observerErr := d.emitStepEvent(ctx, step.key, step.name, state.StatusFailed, "", err.Error()); observerErr != nil {
				return fmt.Errorf("failed to emit failed step event for %s: %w", step.key, observerErr)
			}
			return err
		}

		if err := d.emitStepEvent(ctx, step.key, step.name, state.StatusSuccess, "", ""); err != nil {
			return fmt.Errorf("failed to emit success step event for %s: %w", step.key, err)
		}
	}

	if err := d.emitStepEvent(ctx, types.StepAWSModelDeleteComplete, types.ModelStepDisplayName[types.StepAWSModelDeleteComplete], state.StatusSuccess, "", ""); err != nil {
		return err
	}

	return nil
}

func (d *DeleteDeployer) deleteSteps() []deleteStep {
	bindings := map[string]deleteStep{
		types.StepAWSModelS3Delete: {fn: d.deleteS3, ready: d.artifactsAbsent},
	}
	var steps []deleteStep
	for _, descriptor := range types.ModelSteps.Steps(types.StepSequenceDelete) {
		if descriptor.Phase == types.StepPhaseLifecycle {
			continue
		}
		step := bindings[descriptor.Key]
		step.key = descriptor.Key
		step.name = descriptor.Name
		steps = append(steps, step)
	}
	return steps
}

func (d *DeleteDeployer) artifactsAbsent(ctx context.Context) (bool, string) {
	if d.bucket == "" {
		return true, "project storage bucket is not configured"
	}
	if d.model.ID == "" {
		return true, "model ID is missing"
	}
	empty, err := d.modelPrefixEmpty(ctx)
	if err != nil {
		return false, ""
	}
	if empty {
		return true, "model data already absent in S3"
	}
	return false, ""
}

func (d *DeleteDeployer) auditDeleteReadiness(ctx context.Context) map[string]bool {
	readiness := map[string]bool{
		types.StepAWSModelDeleteStart:    true,
		types.StepAWSModelDeleteComplete: true,
		types.StepAWSModelS3Delete:       d.bucket == "" || d.model.ID == "",
	}
	if readiness[types.StepAWSModelS3Delete] {
		return readiness
	}
	empty, err := d.modelPrefixEmpty(ctx)
	if err == nil && empty {
		readiness[types.StepAWSModelS3Delete] = true
	}
	return readiness
}

func (d *DeleteDeployer) deleteS3(ctx context.Context) error {
	return d.provider.DeleteModelArtifacts(ctx, d.bucket, d.model.ID)
}

func (d *DeleteDeployer) modelPrefixEmpty(ctx context.Context) (bool, error) {
	region := d.provider.Region()
	if region == "" {
		return false, fmt.Errorf("region is required for model delete")
	}
	client := d.s3Client
	if client == nil || d.s3Region != region {
		var err error
		client, err = d.provider.ModelS3(region)
		if err != nil {
			return false, err
		}
		if client == nil {
			return false, fmt.Errorf("model S3 client is not configured")
		}
		d.s3Client = client
		d.s3Region = region
	}
	for _, prefix := range []string{
		defaults.ModelPrefix(d.model.ID),
		defaults.ModelTaskPrefix(d.model.ID),
	} {
		out, err := client.ListObjectsV2(ctx, &s3.ListObjectsV2Input{
			Bucket:  aws.String(d.bucket),
			Prefix:  aws.String(prefix),
			MaxKeys: aws.Int32(1),
		})
		if err != nil {
			return false, err
		}
		if len(out.Contents) > 0 {
			return false, nil
		}
	}
	return true, nil
}

func (d *DeleteDeployer) emitStepEvent(_ context.Context, stepKey, stepName string, status state.Status, message, errMsg string) error {
	if d.stepObserver == nil {
		return nil
	}
	return d.stepObserver(deployment.StepEvent{
		Component: "model", ComponentID: d.model.ID, Operation: "DELETE",
		StepKey:   stepKey,
		StepName:  stepName,
		Status:    status,
		Message:   message,
		Error:     errMsg,
		Timestamp: time.Now().UTC().Format(time.RFC3339),
	})
}
