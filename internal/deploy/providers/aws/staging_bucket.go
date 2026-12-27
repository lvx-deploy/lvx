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
	"strings"

	"lvx-deploy/internal/awsapierr"
	"lvx-deploy/internal/defaults"
	awstags "lvx-deploy/internal/deploy/providers/aws/tags"

	awssdk "github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	s3types "github.com/aws/aws-sdk-go-v2/service/s3/types"
)

const awsRegionUSEast1 = "us-east-1"

// stagingBucketName calculates the project-scoped S3 project storage bucket name.
// componentID is the project ID (e.g. "prj-abc123").
func stagingBucketName(accountID, region, componentID string) (string, error) {
	accountID = strings.TrimSpace(accountID)
	region = strings.TrimSpace(strings.ToLower(region))
	componentID = strings.TrimSpace(strings.ToLower(componentID))

	if accountID == "" {
		return "", fmt.Errorf("failed to build staging bucket name: account ID is required")
	}
	if region == "" {
		return "", fmt.Errorf("failed to build staging bucket name: region is required")
	}
	if componentID == "" {
		return "", fmt.Errorf("failed to build staging bucket name: component ID is required")
	}

	name := fmt.Sprintf(defaults.AWSStorageBucketNameFmt, accountID, region, componentID)
	if len(name) > 63 {
		return "", fmt.Errorf("failed to build staging bucket name: calculated name %q exceeds 63 characters", name)
	}

	return name, nil
}

// ensureStagingBucket creates the S3 bucket if it does not already exist.
func ensureStagingBucket(ctx context.Context, s3Client *s3.Client, region, bucketName string) error {
	input := &s3.CreateBucketInput{Bucket: awssdk.String(bucketName)}
	if region != "" && region != awsRegionUSEast1 {
		input.CreateBucketConfiguration = &s3types.CreateBucketConfiguration{
			LocationConstraint: s3types.BucketLocationConstraint(region),
		}
	}

	_, err := s3Client.CreateBucket(ctx, input)
	if err == nil || awsapierr.HasCode(err, "BucketAlreadyOwnedByYou") {
		return nil
	}
	if awsapierr.HasCode(err, "BucketAlreadyExists") {
		return fmt.Errorf("staging bucket %q already exists and is not owned by this AWS account: %w", bucketName, err)
	}

	return fmt.Errorf("failed to create staging bucket %q: %w", bucketName, err)
}

// tagStagingBucket applies LVX tags to the staging bucket.
func tagStagingBucket(ctx context.Context, s3Client *s3.Client, tagMap map[string]string, bucketName string) error {
	_, err := s3Client.PutBucketTagging(ctx, &s3.PutBucketTaggingInput{
		Bucket: awssdk.String(bucketName),
		Tagging: &s3types.Tagging{
			TagSet: awstags.ToS3Tags(tagMap),
		},
	})
	if err != nil {
		return fmt.Errorf("failed to tag staging bucket %q: %w", bucketName, err)
	}

	return nil
}
