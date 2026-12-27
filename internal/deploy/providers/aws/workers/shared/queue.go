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

package shared

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"

	"lvx-deploy/internal/awsapierr"
	"lvx-deploy/internal/types/common"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/s3"
)

// S3QueueAPI is the S3 subset needed for staging queue read/write/delete operations.
type S3QueueAPI interface {
	GetObject(ctx context.Context, params *s3.GetObjectInput, optFns ...func(*s3.Options)) (*s3.GetObjectOutput, error)
	PutObject(ctx context.Context, params *s3.PutObjectInput, optFns ...func(*s3.Options)) (*s3.PutObjectOutput, error)
	DeleteObject(ctx context.Context, params *s3.DeleteObjectInput, optFns ...func(*s3.Options)) (*s3.DeleteObjectOutput, error)
}

// S3API includes queue operations and object metadata used by both workers.
type S3API interface {
	S3QueueAPI
	HeadObject(context.Context, *s3.HeadObjectInput, ...func(*s3.Options)) (*s3.HeadObjectOutput, error)
}

// ErrQueueConflict is returned by WriteQueue when an S3 ETag precondition check fails,
// indicating a concurrent write has occurred. Callers should re-read and retry.
var ErrQueueConflict = errors.New("queue write conflict: ETag mismatch, re-read and retry")

// ReadQueue fetches the staging queue JSON from S3 and returns the decoded queue and its ETag.
// If the object does not exist (NoSuchKey), it returns (nil, "", nil) - callers should treat
// a nil queue as an empty/uninitialised queue.
func ReadQueue(ctx context.Context, client S3QueueAPI, bucket, key string) (*common.StagingQueue, string, error) {
	out, err := client.GetObject(ctx, &s3.GetObjectInput{
		Bucket: aws.String(bucket),
		Key:    aws.String(key),
	})
	if err != nil {
		if awsapierr.HasCode(err, "NoSuchKey") {
			return nil, "", nil
		}
		return nil, "", fmt.Errorf("failed to read staging queue at s3://%s/%s: %w", bucket, key, err)
	}
	defer out.Body.Close()

	body, err := io.ReadAll(out.Body)
	if err != nil {
		return nil, "", fmt.Errorf("failed to read staging queue body: %w", err)
	}

	var q common.StagingQueue
	if err := json.Unmarshal(body, &q); err != nil {
		return nil, "", fmt.Errorf("failed to decode staging queue JSON: %w", err)
	}

	return &q, aws.ToString(out.ETag), nil
}

// WriteQueue serialises the queue to JSON and writes it to S3 with optional optimistic locking.
//
// If etag is non-empty it is used as an S3 If-Match precondition header. When S3 rejects the
// write because the stored ETag no longer matches, WriteQueue returns ErrQueueConflict so the
// caller can re-read and retry.
//
// On success it returns the new ETag assigned by S3.
func WriteQueue(ctx context.Context, client S3QueueAPI, bucket, key string, q *common.StagingQueue, etag string) (string, error) {
	data, err := json.Marshal(q)
	if err != nil {
		return "", fmt.Errorf("failed to encode staging queue JSON: %w", err)
	}

	input := &s3.PutObjectInput{
		Bucket:      aws.String(bucket),
		Key:         aws.String(key),
		Body:        bytes.NewReader(data),
		ContentType: aws.String("application/json"),
	}
	if etag != "" {
		input.IfMatch = aws.String(etag)
	}

	out, err := client.PutObject(ctx, input)
	if err != nil {
		if awsapierr.HasCode(err, "PreconditionFailed") {
			return "", ErrQueueConflict
		}
		return "", fmt.Errorf("failed to write staging queue at s3://%s/%s: %w", bucket, key, err)
	}

	return aws.ToString(out.ETag), nil
}
