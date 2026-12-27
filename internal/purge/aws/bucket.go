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
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strings"

	sdk "github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	s3types "github.com/aws/aws-sdk-go-v2/service/s3/types"
	"lvx-deploy/internal/awsapierr"
	"lvx-deploy/internal/defaults"
	awstags "lvx-deploy/internal/deploy/providers/aws/tags"
)

type BucketAPI interface {
	GetBucketLocation(context.Context, *s3.GetBucketLocationInput, ...func(*s3.Options)) (*s3.GetBucketLocationOutput, error)
	GetBucketTagging(context.Context, *s3.GetBucketTaggingInput, ...func(*s3.Options)) (*s3.GetBucketTaggingOutput, error)
	ListObjectVersions(context.Context, *s3.ListObjectVersionsInput, ...func(*s3.Options)) (*s3.ListObjectVersionsOutput, error)
	DeleteObjects(context.Context, *s3.DeleteObjectsInput, ...func(*s3.Options)) (*s3.DeleteObjectsOutput, error)
	DeleteBucket(context.Context, *s3.DeleteBucketInput, ...func(*s3.Options)) (*s3.DeleteBucketOutput, error)
}

// DeleteProjectBucket deletes only the deterministic project bucket after
// checking its owner and project tags. It removes every object version and
// delete marker, including unversioned objects, before deleting the bucket.
func DeleteProjectBucket(ctx context.Context, client BucketAPI, accountID, region, projectID, bucket string) error {
	if client == nil || strings.TrimSpace(accountID) == "" || strings.TrimSpace(region) == "" || strings.TrimSpace(projectID) == "" {
		return fmt.Errorf("account, region, project and S3 client are required")
	}
	expected := fmt.Sprintf(defaults.AWSStorageBucketNameFmt, accountID, strings.ToLower(region), strings.ToLower(projectID))
	if bucket != expected {
		return fmt.Errorf("bucket %q is not the expected project bucket", bucket)
	}
	location, err := client.GetBucketLocation(ctx, &s3.GetBucketLocationInput{Bucket: sdk.String(bucket), ExpectedBucketOwner: sdk.String(accountID)})
	if awsapierr.HasCode(err, "NoSuchBucket") {
		return nil
	}
	if err != nil {
		return fmt.Errorf("read project bucket region: %w", err)
	}
	if location == nil {
		return fmt.Errorf("cannot verify project bucket region")
	}
	bucketRegion := string(location.LocationConstraint)
	if bucketRegion == "" {
		bucketRegion = "us-east-1"
	}
	if bucketRegion == "EU" {
		bucketRegion = "eu-west-1"
	}
	if bucketRegion != region {
		return fmt.Errorf("project bucket is in region %s, not %s", bucketRegion, region)
	}
	tagged, err := client.GetBucketTagging(ctx, &s3.GetBucketTaggingInput{Bucket: sdk.String(bucket), ExpectedBucketOwner: sdk.String(accountID)})
	if awsapierr.HasCode(err, "NoSuchBucket") {
		return nil
	}
	if err != nil {
		return fmt.Errorf("read project bucket tags: %w", err)
	}
	if tagged == nil {
		return fmt.Errorf("cannot verify project bucket tags")
	}
	tags := map[string]string{}
	for _, tag := range tagged.TagSet {
		tags[sdk.ToString(tag.Key)] = sdk.ToString(tag.Value)
	}
	if !awstags.BelongsToDeployProject(tags, projectID) {
		return fmt.Errorf("bucket %s is not tagged as managed by project %s", bucket, projectID)
	}
	// Repeatedly list the first page: deleting while following continuation
	// markers can skip versions. Fail on an unchanged page rather than loop.
	previous := ""
	for {
		page, err := client.ListObjectVersions(ctx, &s3.ListObjectVersionsInput{Bucket: sdk.String(bucket), ExpectedBucketOwner: sdk.String(accountID)})
		if awsapierr.HasCode(err, "NoSuchBucket") {
			return nil
		}
		if err != nil {
			return fmt.Errorf("list project bucket versions: %w", err)
		}
		if page == nil {
			return fmt.Errorf("empty project bucket version response")
		}
		objects := make([]s3types.ObjectIdentifier, 0, len(page.Versions)+len(page.DeleteMarkers))
		for _, v := range page.Versions {
			objects = append(objects, s3types.ObjectIdentifier{Key: v.Key, VersionId: v.VersionId})
		}
		for _, v := range page.DeleteMarkers {
			objects = append(objects, s3types.ObjectIdentifier{Key: v.Key, VersionId: v.VersionId})
		}
		if len(objects) == 0 {
			if sdk.ToBool(page.IsTruncated) {
				return fmt.Errorf("truncated project bucket listing without versions")
			}
			break
		}
		signature := sha256.New()
		for _, obj := range objects {
			if obj.Key == nil || obj.VersionId == nil || sdk.ToString(obj.Key) == "" || sdk.ToString(obj.VersionId) == "" {
				return fmt.Errorf("project bucket listing contains an invalid object version")
			}
			_, _ = fmt.Fprintf(signature, "%d:%s%d:%s", len(sdk.ToString(obj.Key)), sdk.ToString(obj.Key), len(sdk.ToString(obj.VersionId)), sdk.ToString(obj.VersionId))
		}
		digest := hex.EncodeToString(signature.Sum(nil))
		if digest == previous {
			return fmt.Errorf("project bucket versions did not change after deletion")
		}
		previous = digest
		deleted, err := client.DeleteObjects(ctx, &s3.DeleteObjectsInput{Bucket: sdk.String(bucket), ExpectedBucketOwner: sdk.String(accountID), Delete: &s3types.Delete{Objects: objects, Quiet: sdk.Bool(true)}})
		if err != nil {
			return fmt.Errorf("delete project bucket versions: %w", err)
		}
		if deleted == nil {
			return fmt.Errorf("empty S3 batch delete response")
		}
		if len(deleted.Errors) > 0 {
			return fmt.Errorf("S3 reported %d object version deletion failures", len(deleted.Errors))
		}
	}
	_, err = client.DeleteBucket(ctx, &s3.DeleteBucketInput{Bucket: sdk.String(bucket), ExpectedBucketOwner: sdk.String(accountID)})
	if awsapierr.HasCode(err, "NoSuchBucket") {
		return nil
	}
	if err != nil {
		return fmt.Errorf("delete project bucket %s: %w", bucket, err)
	}
	return nil
}
