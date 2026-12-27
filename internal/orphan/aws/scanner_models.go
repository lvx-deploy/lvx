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

	"lvx-deploy/internal/deploy/providers/aws/artifacts"
	"lvx-deploy/internal/orphan"
	"lvx-deploy/internal/types/common"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/s3"
)

// scanModelPrefixes lists models/<mdl-*>/ deliverable prefixes and reports any
// whose model ID is not present in state.
func (s *Scanner) scanModelPrefixes(ctx context.Context) ([]orphan.Record, int, error) {
	bucket := strings.TrimSpace(s.project.StorageBucket)
	if bucket == "" {
		return nil, 0, nil
	}

	prefixes, err := s.listChildPrefixes(ctx, bucket, "models/")
	if err != nil {
		return nil, 0, fmt.Errorf("listing model prefixes in bucket %s: %w", bucket, err)
	}

	records := make([]orphan.Record, 0)
	scanned := 0
	for _, prefix := range prefixes {
		scanned++
		modelID := childIDFromPrefix(prefix, "models/")
		if modelID == "" {
			continue
		}
		if _, claimed := s.modelIDs[modelID]; claimed {
			continue
		}
		deliverable := artifacts.DeliverablePrefix(common.ComponentKindModel, modelID)
		records = append(records, orphan.Record{
			Provider:      "aws",
			Region:        s.region,
			Service:       "s3",
			ResourceType:  ResourceTypeModelS3Deliverable,
			ResourceID:    fmt.Sprintf("s3://%s/%s", bucket, deliverable),
			Name:          prefix,
			ComponentID:   modelID,
			Reason:        orphan.ReasonModelNotInState,
			DeletionOrder: deletionOrderModelS3Deliverable,
		})
	}
	return records, scanned, nil
}

// scanModelDeliverableIntegrity reports READY models whose deliverable prefix
// is empty or missing (advisory; not pruneable).
func (s *Scanner) scanModelDeliverableIntegrity(ctx context.Context) ([]orphan.Record, int, error) {
	bucket := strings.TrimSpace(s.project.StorageBucket)
	if bucket == "" || len(s.readyModelIDs) == 0 {
		return nil, 0, nil
	}

	records := make([]orphan.Record, 0)
	scanned := 0
	for modelID := range s.readyModelIDs {
		scanned++
		prefix := artifacts.DeliverablePrefix(common.ComponentKindModel, modelID)
		out, err := s.s3.ListObjectsV2(ctx, &s3.ListObjectsV2Input{
			Bucket:  aws.String(bucket),
			Prefix:  aws.String(prefix),
			MaxKeys: aws.Int32(1),
		})
		if err != nil {
			return nil, scanned, fmt.Errorf("listing model deliverable %s in bucket %s: %w", modelID, bucket, err)
		}
		if len(out.Contents) > 0 {
			continue
		}
		records = append(records, orphan.Record{
			Provider:      "aws",
			Region:        s.region,
			Service:       "s3",
			ResourceType:  ResourceTypeModelS3DeliverableMissing,
			ResourceID:    fmt.Sprintf("s3://%s/%s", bucket, prefix),
			Name:          prefix,
			ComponentID:   modelID,
			Reason:        orphan.ReasonExpectedArtifactMissing,
			DeletionOrder: deletionOrderModelS3Missing,
		})
	}
	return records, scanned, nil
}

// listChildPrefixes returns CommonPrefixes under parentPrefix (must end with "/").
func (s *Scanner) listChildPrefixes(ctx context.Context, bucket, parentPrefix string) ([]string, error) {
	var (
		prefixes          []string
		continuationToken *string
	)
	for {
		out, err := s.s3.ListObjectsV2(ctx, &s3.ListObjectsV2Input{
			Bucket:            aws.String(bucket),
			Prefix:            aws.String(parentPrefix),
			Delimiter:         aws.String("/"),
			ContinuationToken: continuationToken,
		})
		if err != nil {
			return nil, err
		}
		for _, cp := range out.CommonPrefixes {
			p := aws.ToString(cp.Prefix)
			if p != "" {
				prefixes = append(prefixes, p)
			}
		}
		if !aws.ToBool(out.IsTruncated) {
			break
		}
		continuationToken = out.NextContinuationToken
	}
	return prefixes, nil
}

// childIDFromPrefix extracts the first path segment under parentPrefix.
// e.g. parent "models/", prefix "models/mdl-abc/" → "mdl-abc".
func childIDFromPrefix(prefix, parentPrefix string) string {
	prefix = strings.TrimSpace(prefix)
	parentPrefix = strings.TrimSpace(parentPrefix)
	if !strings.HasPrefix(prefix, parentPrefix) {
		return ""
	}
	rest := strings.TrimSuffix(strings.TrimPrefix(prefix, parentPrefix), "/")
	if rest == "" || strings.Contains(rest, "/") {
		return ""
	}
	return rest
}
