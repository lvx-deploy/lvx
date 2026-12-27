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

// Package artifacts owns project-bucket S3 lifecycle for staging/build
// deliverables vs ephemeral task metadata.
package artifacts

import (
	"context"
	"fmt"

	"lvx-deploy/internal/types/common"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/s3"
)

// QueueCleaner removes a component's staging queue entry from S3.
// Injected by the AWS provider to avoid importing the parent package.
type QueueCleaner interface {
	RemoveModelTasks(ctx context.Context, bucket, modelID string) error
}

// Manager classifies and deletes project-bucket staging/build objects.
type Manager struct {
	client S3API
	queues QueueCleaner
}

// NewManager builds a Manager using the given AWS config and region.
func NewManager(cfg aws.Config, region string) *Manager {
	client := s3.NewFromConfig(cfg, func(opts *s3.Options) {
		opts.Region = region
	})
	return New(client, nil)
}

// New constructs a Manager with an injected S3 client and optional queue cleaner.
func New(client S3API, queues QueueCleaner) *Manager {
	return &Manager{client: client, queues: queues}
}

// WithQueueCleaner returns a Manager that removes staging queue entries on delete.
func (m *Manager) WithQueueCleaner(queues QueueCleaner) *Manager {
	if m == nil {
		return nil
	}
	return &Manager{client: m.client, queues: queues}
}

// ReclaimEphemeral best-effort removes ephemeral staging/build objects after a
// successful reconcile. It never fails the caller for S3 errors (returns nil).
// Deliverables (model weights + manifest) are preserved.
func (m *Manager) ReclaimEphemeral(ctx context.Context, bucket string, kind common.ComponentKind, id string) error {
	if m == nil || m.client == nil || bucket == "" || id == "" {
		return nil
	}
	if prefix := EphemeralPrefix(kind, id); prefix != "" {
		_ = deletePrefix(ctx, m.client, bucket, prefix)
	}
	deleteKeys(ctx, m.client, bucket, EphemeralKeys(kind, id))
	return nil
}

// DeleteComponentS3 removes all project-bucket S3 objects owned by the component
// and purges its staging queue entry when applicable. Failures are returned.
func (m *Manager) DeleteComponentS3(ctx context.Context, bucket string, kind common.ComponentKind, id string) error {
	if m == nil || m.client == nil {
		return nil
	}
	if bucket == "" || id == "" {
		return nil
	}

	switch kind {
	case common.ComponentKindModel:
		for _, prefix := range DeleteAllPrefixes(kind, id) {
			if err := deletePrefix(ctx, m.client, bucket, prefix); err != nil {
				return fmt.Errorf("deleting model artifacts for %s: %w", id, err)
			}
		}
		if m.queues != nil {
			if err := m.queues.RemoveModelTasks(ctx, bucket, id); err != nil {
				return fmt.Errorf("removing model %s from staging queue: %w", id, err)
			}
		}
	case common.ComponentKindImage:
		// Image S3 objects are ephemeral-only; AMI teardown is separate.
		for _, prefix := range DeleteAllPrefixes(kind, id) {
			if err := deletePrefix(ctx, m.client, bucket, prefix); err != nil {
				return fmt.Errorf("deleting image build artifacts for %s: %w", id, err)
			}
		}
		deleteKeys(ctx, m.client, bucket, EphemeralKeys(kind, id))
	default:
		return fmt.Errorf("unsupported artifact kind %q", kind)
	}
	return nil
}

// ListOwned returns known S3 key/prefix patterns for the component.
func (m *Manager) ListOwned(kind common.ComponentKind, id string) []string {
	return ownedPatterns(kind, id)
}
