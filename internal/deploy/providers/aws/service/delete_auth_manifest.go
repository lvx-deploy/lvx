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

package service

import (
	"context"
	"fmt"

	"lvx-deploy/internal/awsapierr"
	"lvx-deploy/internal/defaults"

	awssdk "github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/s3"
)

// deleteServiceAuthManifest removes the per-service auth allowlist JSON from the
// project bucket. Idempotent when the object is already absent.
func (d *Deployer) deleteServiceAuthManifest(ctx context.Context) error {
	bucket := d.provider.StagingBucket()
	if bucket == "" {
		return nil
	}

	clients, err := d.clientsForRegion()
	if err != nil {
		return err
	}
	if clients.S3Mutation == nil {
		return fmt.Errorf("service S3 mutation client is not configured")
	}
	s3Client := clients.S3Mutation

	key := defaults.ServiceAuthManifestKey(d.service.ID)
	_, err = s3Client.DeleteObject(ctx, &s3.DeleteObjectInput{
		Bucket: awssdk.String(bucket),
		Key:    awssdk.String(key),
	})
	if err != nil {
		if awsapierr.NotFound(err) || awsapierr.HasCode(err, "NoSuchKey") {
			d.state.AuthManifestPresent = false
			return nil
		}
		return fmt.Errorf("failed to delete auth manifest s3://%s/%s: %w", bucket, key, err)
	}

	d.state.AuthManifestPresent = false
	return nil
}
