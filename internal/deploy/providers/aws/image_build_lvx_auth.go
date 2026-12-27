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
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"

	"lvx-deploy/internal/defaults"
	"lvx-deploy/internal/deploy"
	"lvx-deploy/internal/lvxauth/build"
	"lvx-deploy/internal/version"

	awssdk "github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	smithyhttp "github.com/aws/smithy-go/transport/http"
)

const (
	lvxAuthCLIVerMetadataKey = "lvx-deploy-ver"
	lvxAuthSHA256MetadataKey = "lvx-auth-sha256"
	// Reject / skip-match empty or truncated S3 objects (real binaries are ~10MiB).
	lvxAuthMinObjectBytes = 1_000_000
)

type lvxAuthS3API interface {
	HeadObject(ctx context.Context, params *s3.HeadObjectInput, optFns ...func(*s3.Options)) (*s3.HeadObjectOutput, error)
	PutObject(ctx context.Context, params *s3.PutObjectInput, optFns ...func(*s3.Options)) (*s3.PutObjectOutput, error)
}

type lvxAuthArchAction int

const (
	lvxAuthArchSkipped lvxAuthArchAction = iota
	lvxAuthArchCreated
	lvxAuthArchUpdated
)

// ensureLvxAuthBinariesUploaded stages the sidecars required by the image workers.
// Reuse an S3 object only when its size and SHA-256 match the local binary.
func ensureLvxAuthBinariesUploaded(ctx context.Context, client lvxAuthS3API, bucket string, architectures []string, hooks *deploy.LvxAuthUploadHooks) (deploy.LvxAuthBinaryResult, error) {
	result := deploy.LvxAuthBinaryResult{Bucket: bucket}
	var created, updated bool
	for _, arch := range architectures {
		data, err := build.Binary(ctx, arch)
		if err != nil {
			return result, err
		}
		action, err := uploadLvxAuth(ctx, client, bucket, arch, data, hooks)
		if err != nil {
			return result, err
		}
		switch action {
		case lvxAuthArchCreated:
			created = true
		case lvxAuthArchUpdated:
			updated = true
		}
	}
	switch {
	case updated:
		result.Outcome = deploy.LvxAuthBinaryUpdated
	case created:
		result.Outcome = deploy.LvxAuthBinaryCreated
	default:
		result.Outcome = deploy.LvxAuthBinaryUnchanged
		result.Skipped = true
	}
	return result, nil
}

func isLvxAuthObjectMissing(err error) bool {
	var respErr *smithyhttp.ResponseError
	if errors.As(err, &respErr) && respErr.HTTPStatusCode() == 404 {
		return true
	}
	return false
}

func uploadLvxAuth(ctx context.Context, client lvxAuthS3API, bucket, arch string, data []byte, hooks *deploy.LvxAuthUploadHooks) (lvxAuthArchAction, error) {
	if len(data) < lvxAuthMinObjectBytes {
		return lvxAuthArchSkipped, fmt.Errorf("lvx-auth for linux/%s is too small (%d bytes)", arch, len(data))
	}
	sum := sha256.Sum256(data)
	hash := hex.EncodeToString(sum[:])

	key := defaults.LvxAuthBinaryKey(arch)
	existed, same, err := lvxAuthObjectStatus(ctx, client, bucket, key, hash, int64(len(data)))
	if err != nil {
		return lvxAuthArchSkipped, err
	}
	if same {
		return lvxAuthArchSkipped, nil
	}

	if hooks != nil && hooks.OnArchUploadStart != nil {
		hooks.OnArchUploadStart(arch)
	}

	_, err = client.PutObject(ctx, &s3.PutObjectInput{
		Bucket:        awssdk.String(bucket),
		Key:           awssdk.String(key),
		Body:          bytes.NewReader(data),
		ContentLength: awssdk.Int64(int64(len(data))),
		ContentType:   awssdk.String("application/octet-stream"),
		Metadata: map[string]string{
			lvxAuthCLIVerMetadataKey: version.CurrentCLIVer,
			lvxAuthSHA256MetadataKey: hash,
		},
	})
	if err != nil {
		return lvxAuthArchSkipped, fmt.Errorf("upload lvx-auth to s3://%s/%s: %w", bucket, key, err)
	}
	if hooks != nil && hooks.OnArchUploadComplete != nil {
		hooks.OnArchUploadComplete(arch)
	}
	if existed {
		return lvxAuthArchUpdated, nil
	}
	return lvxAuthArchCreated, nil
}

// lvxAuthObjectStatus reports whether the object exists and whether it already
// matches wantHash/wantSize (usable as-is).
func lvxAuthObjectStatus(ctx context.Context, client lvxAuthS3API, bucket, key, wantHash string, wantSize int64) (existed, same bool, err error) {
	out, err := client.HeadObject(ctx, &s3.HeadObjectInput{
		Bucket: awssdk.String(bucket),
		Key:    awssdk.String(key),
	})
	if err != nil {
		if isLvxAuthObjectMissing(err) {
			return false, false, nil
		}
		return false, false, fmt.Errorf("head lvx-auth binary s3://%s/%s: %w", bucket, key, err)
	}
	existed = true
	if out.ContentLength == nil || awssdk.ToInt64(out.ContentLength) < lvxAuthMinObjectBytes {
		return existed, false, nil
	}
	if wantSize > 0 && awssdk.ToInt64(out.ContentLength) != wantSize {
		return existed, false, nil
	}
	if out.Metadata == nil || out.Metadata[lvxAuthSHA256MetadataKey] != wantHash {
		return existed, false, nil
	}
	return existed, true, nil
}

func lvxAuthObjectMatches(ctx context.Context, client lvxAuthS3API, bucket, key, wantHash string, wantSize int64) (bool, error) {
	_, same, err := lvxAuthObjectStatus(ctx, client, bucket, key, wantHash, wantSize)
	return same, err
}
