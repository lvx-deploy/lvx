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

	"lvx-deploy/internal/defaults"
	"lvx-deploy/internal/orphan"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/s3"
)

// scanServiceAuthManifests lists .lvx-deploy/auth/<srv-*.json> objects in the project
// bucket and reports manifests for services no longer in state.
func (s *Scanner) scanServiceAuthManifests(ctx context.Context) ([]orphan.Record, int, error) {
	bucket := strings.TrimSpace(s.project.StorageBucket)
	if bucket == "" {
		return nil, 0, nil
	}

	keys, err := s.listObjectKeys(ctx, bucket, defaults.S3KeyServiceAuthParent)
	if err != nil {
		return nil, 0, fmt.Errorf("listing service auth objects in bucket %s: %w", bucket, err)
	}

	records := make([]orphan.Record, 0)
	scanned := 0
	for _, key := range keys {
		scanned++
		serviceID := serviceIDFromAuthObjectKey(key)
		if serviceID == "" {
			continue
		}
		if _, ok := s.serviceIDs[serviceID]; ok {
			continue
		}
		records = append(records, orphan.Record{
			Provider:      "aws",
			Region:        s.region,
			Service:       "s3",
			ResourceType:  ResourceTypeServiceAuthManifest,
			ResourceID:    fmt.Sprintf("s3://%s/%s", bucket, key),
			Name:          key,
			ComponentID:   serviceID,
			Reason:        orphan.ReasonServiceIDNotInState,
			DeletionOrder: deletionOrderServiceAuthManifest,
		})
	}
	return records, scanned, nil
}

func serviceIDFromAuthObjectKey(key string) string {
	key = strings.TrimSpace(key)
	parent := strings.TrimSpace(defaults.S3KeyServiceAuthParent)
	if !strings.HasPrefix(key, parent) || !strings.HasSuffix(key, ".json") {
		return ""
	}
	name := strings.TrimPrefix(key, parent)
	name = strings.TrimSuffix(name, ".json")
	if name == "" || strings.Contains(name, "/") {
		return ""
	}
	return name
}

func (s *Scanner) listObjectKeys(ctx context.Context, bucket, prefix string) ([]string, error) {
	var (
		keys              []string
		continuationToken *string
	)
	for {
		out, err := s.s3.ListObjectsV2(ctx, &s3.ListObjectsV2Input{
			Bucket:            aws.String(bucket),
			Prefix:            aws.String(prefix),
			ContinuationToken: continuationToken,
		})
		if err != nil {
			return nil, err
		}
		for _, obj := range out.Contents {
			if k := aws.ToString(obj.Key); k != "" {
				keys = append(keys, k)
			}
		}
		if !aws.ToBool(out.IsTruncated) {
			break
		}
		continuationToken = out.NextContinuationToken
	}
	return keys, nil
}
