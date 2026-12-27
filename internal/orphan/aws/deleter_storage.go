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

	"github.com/aws/aws-sdk-go-v2/service/s3"
	smtypes "github.com/aws/aws-sdk-go-v2/service/secretsmanager/types"
	"lvx-deploy/internal/awsapierr"
	"lvx-deploy/internal/deploy/providers/aws/imageops"

	"errors"

	"github.com/aws/aws-sdk-go-v2/aws"
	"lvx-deploy/internal/deploy/providers/aws/artifacts"

	"github.com/aws/aws-sdk-go-v2/service/ec2"

	"github.com/aws/aws-sdk-go-v2/service/secretsmanager"
)

func (d *Deleter) deleteBootstrapStack(ctx context.Context, stackName string) error {
	stackName = strings.TrimSpace(stackName)
	if stackName == "" {
		return fmt.Errorf("bootstrap stack name is required")
	}
	if d.deleteBootstrapStackFn == nil {
		return fmt.Errorf("bootstrap stack deleter is not configured (operator credentials required)")
	}
	if err := d.deleteBootstrapStackFn(ctx, stackName); err != nil {
		return fmt.Errorf("failed to delete bootstrap stack %s: %w", stackName, err)
	}
	return nil
}

// emptyBucket deletes all objects in a bucket in batches of 1000 (the S3 DeleteObjects maximum).
func (d *Deleter) emptyBucket(ctx context.Context, bucketName string) error {
	return artifacts.PaginatedDeleteObjects(ctx, d.s3, bucketName, "", artifacts.PaginatedDeleteOpts{
		NoSuchBucketOK: true,
		WrapListErr: func(err error) error {
			return fmt.Errorf("failed to list objects in bucket %s: %w", bucketName, err)
		},
		WrapDeleteErr: func(err error) error {
			return fmt.Errorf("failed to delete objects from bucket %s: %w", bucketName, err)
		},
	})
}

func (d *Deleter) deleteStagingBucket(ctx context.Context, bucketName string) error {
	if d.s3 == nil {
		return fmt.Errorf("s3 client not configured")
	}
	if err := d.emptyBucket(ctx, bucketName); err != nil {
		return err
	}
	_, err := d.s3.DeleteBucket(ctx, &s3.DeleteBucketInput{Bucket: aws.String(bucketName)})
	if err == nil {
		return nil
	}
	if awsapierr.HasCode(err, "NoSuchBucket") {
		return nil
	}
	if awsapierr.HasCode(err, "BucketNotEmpty") {
		return fmt.Errorf("failed to delete staging bucket %s: bucket is not empty; check for remaining object versions, delete markers, or concurrent writes: %w", bucketName, err)
	}
	return fmt.Errorf("failed to delete staging bucket %s: %w", bucketName, err)
}

// deleteS3Prefix deletes all objects under an s3://bucket/prefix/ resource ID.
func (d *Deleter) deleteS3Prefix(ctx context.Context, resourceID string) error {
	if d.s3 == nil {
		return fmt.Errorf("s3 client not configured")
	}
	bucket, prefix, ok := parseS3URI(resourceID)
	if !ok {
		return fmt.Errorf("invalid s3 prefix resource ID %q", resourceID)
	}
	return artifacts.PaginatedDeleteObjects(ctx, d.s3, bucket, prefix, artifacts.PaginatedDeleteOpts{
		NoSuchBucketOK: true,
		WrapListErr: func(err error) error {
			return fmt.Errorf("failed to list objects under %s: %w", resourceID, err)
		},
		WrapDeleteErr: func(err error) error {
			return fmt.Errorf("failed to delete objects under %s: %w", resourceID, err)
		},
	})
}

// parseS3URI parses s3://bucket/key into bucket and key. key may be empty.
func parseS3URI(uri string) (bucket, key string, ok bool) {
	const scheme = "s3://"
	uri = strings.TrimSpace(uri)
	if !strings.HasPrefix(uri, scheme) {
		return "", "", false
	}
	rest := uri[len(scheme):]
	slash := strings.IndexByte(rest, '/')
	if slash <= 0 {
		return "", "", false
	}
	bucket = rest[:slash]
	key = rest[slash+1:]
	if bucket == "" {
		return "", "", false
	}
	return bucket, key, true
}

func (d *Deleter) deleteAMI(ctx context.Context, amiID string) error {
	amiID = strings.TrimSpace(amiID)
	if amiID == "" {
		return nil
	}

	snapshots, err := d.snapshotIDsForAMI(ctx, amiID)
	if err != nil {
		return err
	}

	err = imageops.Deregister(ctx, d.ec2, amiID)
	if awsapierr.NotFound(err) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("failed to deregister AMI %s: %w", amiID, err)
	}

	for _, snapshotID := range snapshots {
		delErr := imageops.DeleteSnapshot(ctx, d.ec2, snapshotID)
		if awsapierr.NotFound(delErr) {
			continue
		}
		if delErr != nil {
			return fmt.Errorf("failed to delete snapshot %s for AMI %s: %w", snapshotID, amiID, delErr)
		}
	}
	return nil
}

func (d *Deleter) snapshotIDsForAMI(ctx context.Context, amiID string) ([]string, error) {
	out, err := d.ec2.DescribeImages(ctx, &ec2.DescribeImagesInput{
		ImageIds: []string{amiID},
	})
	if awsapierr.NotFound(err) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("failed to describe AMI %s: %w", amiID, err)
	}
	if len(out.Images) == 0 {
		return nil, nil
	}

	var snapshotIDs []string
	for _, bd := range out.Images[0].BlockDeviceMappings {
		if bd.Ebs == nil {
			continue
		}
		if sid := aws.ToString(bd.Ebs.SnapshotId); sid != "" {
			snapshotIDs = append(snapshotIDs, sid)
		}
	}
	return snapshotIDs, nil
}

func (d *Deleter) deleteDockerHubSecret(ctx context.Context, secretARN string) error {
	if d.secretsManager == nil {
		return fmt.Errorf("secrets manager client not configured")
	}
	_, err := d.secretsManager.DeleteSecret(ctx, &secretsmanager.DeleteSecretInput{
		SecretId:                   aws.String(secretARN),
		ForceDeleteWithoutRecovery: aws.Bool(true),
	})
	if err != nil {
		var notFound *smtypes.ResourceNotFoundException
		if errors.As(err, &notFound) {
			return nil
		}
		return fmt.Errorf("failed to delete Docker Hub credentials secret %s: %w", secretARN, err)
	}
	return nil
}

func (d *Deleter) deleteHuggingFaceSecret(ctx context.Context, secretARN string) error {
	if d.secretsManager == nil {
		return fmt.Errorf("secrets manager client not configured")
	}
	_, err := d.secretsManager.DeleteSecret(ctx, &secretsmanager.DeleteSecretInput{
		SecretId:                   aws.String(secretARN),
		ForceDeleteWithoutRecovery: aws.Bool(true),
	})
	if err != nil {
		var notFound *smtypes.ResourceNotFoundException
		if errors.As(err, &notFound) {
			return nil
		}
		return fmt.Errorf("failed to delete Hugging Face credentials secret %s: %w", secretARN, err)
	}
	return nil
}

func (d *Deleter) deleteKeySecret(ctx context.Context, secretARN string) error {
	if d.secretsManager == nil {
		return fmt.Errorf("secrets manager client not configured")
	}
	_, err := d.secretsManager.DeleteSecret(ctx, &secretsmanager.DeleteSecretInput{
		SecretId:                   aws.String(secretARN),
		ForceDeleteWithoutRecovery: aws.Bool(true),
	})
	if err != nil {
		var notFound *smtypes.ResourceNotFoundException
		if errors.As(err, &notFound) {
			return nil
		}
		return fmt.Errorf("failed to delete API key secret %s: %w", secretARN, err)
	}
	return nil
}
