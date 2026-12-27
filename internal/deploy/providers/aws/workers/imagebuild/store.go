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

package imagebuild

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"

	"lvx-deploy/internal/awsapierr"
	"lvx-deploy/internal/defaults"
	"lvx-deploy/internal/deploy/providers/aws/workers/shared"
	"lvx-deploy/internal/types/common"

	awssdk "github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/s3"
)

func ReadBuildTask(ctx context.Context, client shared.S3QueueAPI, bucket, imageID string) (*common.StagingTask, error) {
	key := defaults.ImageBuildTaskKey(imageID)
	out, err := client.GetObject(ctx, &s3.GetObjectInput{
		Bucket: awssdk.String(bucket),
		Key:    awssdk.String(key),
	})
	if err != nil {
		if awsapierr.HasCode(err, "NoSuchKey") {
			return nil, nil
		}
		return nil, fmt.Errorf("GetObject s3://%s/%s: %w", bucket, key, err)
	}
	defer out.Body.Close()
	body, err := io.ReadAll(out.Body)
	if err != nil {
		return nil, err
	}
	var task common.StagingTask
	if err := json.Unmarshal(body, &task); err != nil {
		return nil, fmt.Errorf("decode build task: %w", err)
	}
	return &task, nil
}

func WriteBuildTask(ctx context.Context, client shared.S3QueueAPI, bucket, imageID string, task *common.StagingTask) error {
	if task == nil {
		return nil
	}
	key := defaults.ImageBuildTaskKey(imageID)
	data, err := json.Marshal(task)
	if err != nil {
		return err
	}
	_, err = client.PutObject(ctx, &s3.PutObjectInput{
		Bucket:      awssdk.String(bucket),
		Key:         awssdk.String(key),
		Body:        bytes.NewReader(data),
		ContentType: awssdk.String("application/json"),
	})
	return err
}
