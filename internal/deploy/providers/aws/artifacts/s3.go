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

package artifacts

import (
	"context"
	"fmt"
	"strings"

	"lvx-deploy/internal/awsapierr"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	s3types "github.com/aws/aws-sdk-go-v2/service/s3/types"
)

const (
	maxDeleteErrorCodes      = 3
	maxDeleteErrorCodeLength = 48
)

// S3ListDeleteAPI is the S3 subset used for paginated prefix/bucket emptying.
type S3ListDeleteAPI interface {
	ListObjectsV2(ctx context.Context, params *s3.ListObjectsV2Input, optFns ...func(*s3.Options)) (*s3.ListObjectsV2Output, error)
	DeleteObjects(ctx context.Context, params *s3.DeleteObjectsInput, optFns ...func(*s3.Options)) (*s3.DeleteObjectsOutput, error)
}

// S3API is the S3 subset used by the artifact manager.
type S3API interface {
	S3ListDeleteAPI
	DeleteObject(ctx context.Context, params *s3.DeleteObjectInput, optFns ...func(*s3.Options)) (*s3.DeleteObjectOutput, error)
}

// PaginatedDeleteOpts configures PaginatedDeleteObjects.
type PaginatedDeleteOpts struct {
	// NoSuchBucketOK treats ListObjectsV2 NoSuchBucket as success.
	NoSuchBucketOK bool
	WrapListErr    func(error) error
	WrapDeleteErr  func(error) error
}

// PaginatedDeleteObjects deletes all objects in bucket, optionally limited to prefix.
func PaginatedDeleteObjects(ctx context.Context, client S3ListDeleteAPI, bucket, prefix string, opts PaginatedDeleteOpts) error {
	if bucket == "" {
		return nil
	}
	var continuationToken *string
	for {
		listIn := &s3.ListObjectsV2Input{
			Bucket:            aws.String(bucket),
			ContinuationToken: continuationToken,
		}
		if prefix != "" {
			listIn.Prefix = aws.String(prefix)
		}
		listOut, err := client.ListObjectsV2(ctx, listIn)
		if err != nil {
			if opts.NoSuchBucketOK && awsapierr.HasCode(err, "NoSuchBucket") {
				return nil
			}
			if opts.WrapListErr != nil {
				return opts.WrapListErr(err)
			}
			return err
		}
		if len(listOut.Contents) == 0 {
			return nil
		}

		objects := make([]s3types.ObjectIdentifier, 0, len(listOut.Contents))
		for _, obj := range listOut.Contents {
			if obj.Key == nil {
				continue
			}
			objects = append(objects, s3types.ObjectIdentifier{Key: obj.Key})
		}
		if len(objects) == 0 {
			return nil
		}

		deleteOut, err := client.DeleteObjects(ctx, &s3.DeleteObjectsInput{
			Bucket: aws.String(bucket),
			Delete: &s3types.Delete{Objects: objects, Quiet: aws.Bool(true)},
		})
		if err == nil {
			err = deleteObjectsResponseError(deleteOut)
		}
		if err != nil {
			if opts.WrapDeleteErr != nil {
				return opts.WrapDeleteErr(err)
			}
			return err
		}

		if !aws.ToBool(listOut.IsTruncated) {
			return nil
		}
		continuationToken = listOut.NextContinuationToken
	}
}

// deleteObjectsResponseError catches S3's HTTP-success partial-failure response.
// Keys and service messages are intentionally omitted because they may contain
// project data; only a bounded sample of sanitized service error codes is shown.
func deleteObjectsResponseError(out *s3.DeleteObjectsOutput) error {
	if out == nil || len(out.Errors) == 0 {
		return nil
	}
	codes := make([]string, 0, maxDeleteErrorCodes)
	for _, objectErr := range out.Errors {
		if len(codes) == maxDeleteErrorCodes {
			break
		}
		codes = append(codes, sanitizeDeleteErrorCode(aws.ToString(objectErr.Code)))
	}
	detail := strings.Join(codes, ", ")
	if remaining := len(out.Errors) - len(codes); remaining > 0 {
		detail += fmt.Sprintf(", +%d more", remaining)
	}
	return fmt.Errorf("s3 DeleteObjects reported %d per-object errors (codes: %s)", len(out.Errors), detail)
}

func sanitizeDeleteErrorCode(code string) string {
	code = strings.TrimSpace(code)
	if code == "" {
		return "unknown"
	}
	sanitized := make([]byte, 0, min(len(code), maxDeleteErrorCodeLength))
	for i := 0; i < len(code) && len(sanitized) < maxDeleteErrorCodeLength; i++ {
		char := code[i]
		switch {
		case char >= 'a' && char <= 'z',
			char >= 'A' && char <= 'Z',
			char >= '0' && char <= '9',
			char == '-', char == '_', char == '.':
			sanitized = append(sanitized, char)
		default:
			sanitized = append(sanitized, '_')
		}
	}
	if len(sanitized) == 0 {
		return "unknown"
	}
	return string(sanitized)
}

// deletePrefix deletes all objects under the given prefix. Empty bucket/prefix is a no-op.
func deletePrefix(ctx context.Context, client S3API, bucket, prefix string) error {
	if bucket == "" || prefix == "" {
		return nil
	}
	return PaginatedDeleteObjects(ctx, client, bucket, prefix, PaginatedDeleteOpts{
		WrapListErr: func(err error) error {
			return fmt.Errorf("listing objects under %s: %w", prefix, err)
		},
		WrapDeleteErr: func(err error) error {
			return fmt.Errorf("deleting objects under %s: %w", prefix, err)
		},
	})
}

// deleteKeys best-effort deletes the given object keys. Errors are ignored.
func deleteKeys(ctx context.Context, client S3API, bucket string, keys []string) {
	if bucket == "" {
		return
	}
	for _, key := range keys {
		if key == "" {
			continue
		}
		_, _ = client.DeleteObject(ctx, &s3.DeleteObjectInput{
			Bucket: aws.String(bucket),
			Key:    aws.String(key),
		})
	}
}
