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
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"lvx-deploy/internal/deploy/providers/aws/workers/shared"
	"strings"

	"lvx-deploy/internal/defaults"
	"lvx-deploy/internal/types/common"

	awssdk "github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/s3"
)

// PutServiceAuthManifest writes one service auth manifest JSON to the project bucket.
func PutServiceAuthManifest(ctx context.Context, client shared.S3QueueAPI, bucket string, manifest common.ServiceAuthManifest) error {
	if bucket == "" || manifest.ServiceID == "" {
		return fmt.Errorf("bucket and service_id are required to write auth manifest")
	}
	key := defaults.ServiceAuthManifestKey(manifest.ServiceID)
	data, err := json.Marshal(manifest)
	if err != nil {
		return fmt.Errorf("marshal auth manifest for %s: %w", manifest.ServiceID, err)
	}
	_, err = client.PutObject(ctx, &s3.PutObjectInput{
		Bucket:      awssdk.String(bucket),
		Key:         awssdk.String(key),
		Body:        bytes.NewReader(data),
		ContentType: awssdk.String("application/json"),
	})
	if err != nil {
		return fmt.Errorf("put auth manifest s3://%s/%s: %w", bucket, key, err)
	}
	return nil
}

// SyncServiceAuthManifests writes each service auth manifest to the project staging bucket.
func (p *Provider) SyncServiceAuthManifests(ctx context.Context, bucket string, manifests map[string]common.ServiceAuthManifest) error {
	if bucket == "" || len(manifests) == 0 {
		return nil
	}
	region := p.Region()
	s3Client := s3.NewFromConfig(p.config, func(opts *s3.Options) {
		opts.Region = region
	})
	for serviceID, manifest := range manifests {
		if manifest.ServiceID == "" {
			manifest.ServiceID = serviceID
		}
		if err := PutServiceAuthManifest(ctx, s3Client, bucket, manifest); err != nil {
			return err
		}
	}
	return nil
}

// DeleteServiceAuthManifest removes the per-service auth allowlist JSON from the
// project bucket. Idempotent when the object is already absent.
func DeleteServiceAuthManifest(ctx context.Context, client shared.S3QueueAPI, bucket, serviceID string) error {
	if bucket == "" || serviceID == "" {
		return nil
	}
	key := defaults.ServiceAuthManifestKey(serviceID)
	_, err := client.DeleteObject(ctx, &s3.DeleteObjectInput{
		Bucket: awssdk.String(bucket),
		Key:    awssdk.String(key),
	})
	if err != nil {
		if isAuthManifestNotFound(err) {
			return nil
		}
		return fmt.Errorf("delete auth manifest s3://%s/%s: %w", bucket, key, err)
	}
	return nil
}

func isAuthManifestNotFound(err error) bool {
	if err == nil {
		return false
	}
	var apiErr interface{ ErrorCode() string }
	if errors.As(err, &apiErr) {
		code := strings.ToLower(apiErr.ErrorCode())
		if strings.Contains(code, "notfound") || strings.Contains(code, "nosuchkey") {
			return true
		}
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "not found") || strings.Contains(msg, "nosuchkey")
}
