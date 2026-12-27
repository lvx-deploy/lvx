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
	"fmt"
	"lvx-deploy/internal/awsapierr"
	"lvx-deploy/internal/deploy/providers/aws/workers/shared"
	"lvx-deploy/internal/types/common"

	"lvx-deploy/internal/defaults"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/s3"
)

// removeModelStagingQueueTasks drops all queue tasks for the given model ID from the
// project-level model staging queue on S3. When no tasks remain, the queue object and
// worker heartbeat(s) are deleted so component delete leaves no stray control-plane JSON.
func removeModelStagingQueueTasks(ctx context.Context, client shared.S3QueueAPI, bucket, modelID string) error {
	if modelID == "" {
		return nil
	}

	const maxConflictRetries = 3
	for attempt := 1; attempt <= maxConflictRetries; attempt++ {
		queue, etag, err := shared.ReadQueue(ctx, client, bucket, defaults.S3KeyModelStagingQueue)
		if err != nil {
			return err
		}
		if queue == nil {
			return nil
		}

		filtered := queue.Tasks[:0]
		removed := false
		for _, task := range queue.Tasks {
			if task.ModelID == modelID {
				removed = true
				continue
			}
			filtered = append(filtered, task)
		}
		if len(filtered) > 0 {
			if !removed {
				return nil
			}
			queue.Tasks = filtered
			_, writeErr := shared.WriteQueue(ctx, client, bucket, defaults.S3KeyModelStagingQueue, queue, etag)
			if writeErr == nil {
				return nil
			}
			if !errors.Is(writeErr, shared.ErrQueueConflict) || attempt == maxConflictRetries {
				return writeErr
			}
			continue
		}

		// Empty after filter (or already empty): delete queue + heartbeats.
		if err := deleteStagingQueueObject(ctx, client, bucket, defaults.S3KeyModelStagingQueue); err != nil {
			return err
		}
		deleteStagingQueueHeartbeats(ctx, client, bucket, queue, defaults.ModelWorkerHeartbeatKey)
		return nil
	}

	return fmt.Errorf("failed to update model staging queue after %d retries", maxConflictRetries)
}

func deleteStagingQueueObject(ctx context.Context, client shared.S3QueueAPI, bucket, key string) error {
	if client == nil || bucket == "" || key == "" {
		return nil
	}
	_, err := client.DeleteObject(ctx, &s3.DeleteObjectInput{
		Bucket: aws.String(bucket),
		Key:    aws.String(key),
	})
	if err != nil && !awsapierr.HasCode(err, "NoSuchKey") {
		return fmt.Errorf("failed to delete staging queue at s3://%s/%s: %w", bucket, key, err)
	}
	return nil
}

// deleteStagingQueueHeartbeats best-effort removes liveness objects for the queue ID
// and worker snapshot ID (reconcile historically keys by queue.ID; workers by Worker.ID).
func deleteStagingQueueHeartbeats(
	ctx context.Context,
	client shared.S3QueueAPI,
	bucket string,
	queue *common.StagingQueue,
	heartbeatKey func(string) string,
) {
	if client == nil || bucket == "" || queue == nil || heartbeatKey == nil {
		return
	}
	seen := map[string]struct{}{}
	ids := []string{queue.ID}
	if queue.Worker != nil {
		ids = append(ids, queue.Worker.ID)
	}
	for _, id := range ids {
		if id == "" {
			continue
		}
		key := heartbeatKey(id)
		if key == "" {
			continue
		}
		if _, ok := seen[key]; ok {
			continue
		}
		seen[key] = struct{}{}
		_, _ = client.DeleteObject(ctx, &s3.DeleteObjectInput{
			Bucket: aws.String(bucket),
			Key:    aws.String(key),
		})
	}
}
