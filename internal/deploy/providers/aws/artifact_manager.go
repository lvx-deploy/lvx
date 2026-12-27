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
	"lvx-deploy/internal/deploy/providers/aws/workers/shared"

	"lvx-deploy/internal/deploy/providers/aws/artifacts"

	"github.com/aws/aws-sdk-go-v2/service/s3"
)

// stagingQueueCleaner adapts package-level queue helpers for artifacts.Manager.
type stagingQueueCleaner struct {
	client shared.S3QueueAPI
}

func (c stagingQueueCleaner) RemoveModelTasks(ctx context.Context, bucket, modelID string) error {
	return removeModelStagingQueueTasks(ctx, c.client, bucket, modelID)
}

// artifactManager returns an artifacts.Manager scoped to the provider region,
// with queue cleaners wired to the project staging queues.
func (p *Provider) artifactManager() *artifacts.Manager {
	region := p.Region()
	s3Client := s3.NewFromConfig(p.config, func(opts *s3.Options) {
		opts.Region = region
	})
	return artifacts.New(s3Client, stagingQueueCleaner{client: s3Client})
}
