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
	"strings"

	"lvx-deploy/internal/scalingtelemetry"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/s3"
)

type scalingObjectLister interface {
	ListObjectsV2(context.Context, *s3.ListObjectsV2Input, ...func(*s3.Options)) (*s3.ListObjectsV2Output, error)
}

// The ASG is deleted before this step, so no service instance can recreate
// observations while the prefix is removed. Repeating it is safe on resume.
func (d *Deployer) deleteScalingTelemetry(ctx context.Context) error {
	if !scalingtelemetry.ValidServiceID(d.service.ID) {
		return fmt.Errorf("invalid service ID for scaling telemetry cleanup")
	}
	bucket := d.provider.StagingBucket()
	if bucket == "" {
		return nil
	}
	clients, err := d.clientsForRegion()
	if err != nil {
		return err
	}
	lister, ok := clients.S3Mutation.(scalingObjectLister)
	if !ok {
		return fmt.Errorf("service S3 telemetry listing client is not configured")
	}
	prefix := scalingtelemetry.Prefix(d.service.ID)
	// Delete the first page repeatedly; continuation tokens can otherwise skip
	// objects as the listing is being mutated.
	for {
		page, err := lister.ListObjectsV2(ctx, &s3.ListObjectsV2Input{Bucket: aws.String(bucket), Prefix: aws.String(prefix)})
		if err != nil {
			return fmt.Errorf("list service scaling telemetry: %w", err)
		}
		if page == nil || len(page.Contents) == 0 {
			if page != nil && aws.ToBool(page.IsTruncated) {
				return fmt.Errorf("empty truncated scaling telemetry listing")
			}
			return nil
		}
		for _, object := range page.Contents {
			if object.Key == nil || !strings.HasPrefix(aws.ToString(object.Key), prefix) {
				return fmt.Errorf("scaling telemetry listing contains an invalid key")
			}
			if _, err := clients.S3Mutation.DeleteObject(ctx, &s3.DeleteObjectInput{Bucket: aws.String(bucket), Key: object.Key}); err != nil {
				return fmt.Errorf("delete service scaling telemetry %q: %w", aws.ToString(object.Key), err)
			}
		}
	}
}
