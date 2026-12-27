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
	"github.com/aws/aws-sdk-go-v2/service/ec2"

	"github.com/aws/aws-sdk-go-v2/service/s3"

	"fmt"
	"lvx-deploy/internal/orphan"

	"context"
	"strings"

	ec2types "github.com/aws/aws-sdk-go-v2/service/ec2/types"

	"lvx-deploy/internal/defaults"

	"github.com/aws/aws-sdk-go-v2/aws"

	awstags "lvx-deploy/internal/deploy/providers/aws/tags"
)

func (s *Scanner) scanStagingBuckets(ctx context.Context) ([]orphan.Record, int, error) {
	candidates := s.stagingBucketCandidates()
	records := make([]orphan.Record, 0, len(candidates))
	scanned := 0
	for _, name := range candidates {
		scanned++

		taggingOut, err := s.s3.GetBucketTagging(ctx, &s3.GetBucketTaggingInput{Bucket: aws.String(name)})
		if err != nil {
			// NoSuchTagSet means untagged bucket - not managed by lvx.
			// PermanentRedirect means the bucket lives in a different region; skip it.
			if isS3NoSuchTagSetError(err) || isS3PermanentRedirectError(err) || isS3BucketNotFoundError(err) {
				continue
			}
			return nil, scanned, fmt.Errorf("reading tags for bucket %s: %w", name, err)
		}

		tagMap := toS3TagMap(taggingOut.TagSet)
		if !s.hasManagedTags(tagMap) {
			continue
		}

		record, ok := s.orphanProjectStorageBucket(name, tagMap)
		if ok {
			record.Service = "s3"
			records = append(records, record)
		}
	}

	return records, scanned, nil
}

func (s *Scanner) stagingBucketCandidates() []string {
	seen := make(map[string]struct{})
	out := make([]string, 0, 2)
	add := func(name string) {
		name = strings.TrimSpace(name)
		if name == "" {
			return
		}
		if _, ok := seen[name]; ok {
			return
		}
		seen[name] = struct{}{}
		out = append(out, name)
	}

	add(s.project.StorageBucket)
	if s.project.AccountID != "" && s.projectID != "" && s.region != "" {
		add(fmt.Sprintf(defaults.AWSStorageBucketNameFmt,
			s.project.AccountID,
			strings.ToLower(s.region),
			strings.ToLower(s.projectID),
		))
	}
	return out
}

func (s *Scanner) orphanProjectStorageBucket(name string, tagMap map[string]string) (orphan.Record, bool) {
	if resourceIDMatchesKnown(name, s.project.StorageBucket) {
		return orphan.Record{}, false
	}

	return orphan.Record{
		Provider:      "aws",
		Region:        s.region,
		Service:       "s3",
		ResourceType:  "project_storage_bucket",
		ResourceID:    name,
		Name:          strings.TrimSpace(tagMap["Name"]),
		ComponentID:   s.projectID,
		Reason:        orphan.ReasonProjectStorageNotInState,
		DeletionOrder: deletionOrderStagingBucket,
		Tags:          tagMap,
	}, true
}

func (s *Scanner) scanImages(ctx context.Context) ([]orphan.Record, int, error) {
	// Discover by managed + project only (do not filter on lvx-deploy:component).
	out, err := s.ec2.DescribeImages(ctx, &ec2.DescribeImagesInput{
		Owners: []string{"self"},
		Filters: []ec2types.Filter{
			{Name: aws.String(awstags.TagFilterName("managed")), Values: []string{"true"}},
			{Name: aws.String(awstags.TagFilterName("project_id")), Values: []string{s.projectID}},
		},
	})
	if err != nil {
		return nil, 0, fmt.Errorf("listing tagged project AMIs: %w", err)
	}

	records := make([]orphan.Record, 0)
	scanned := 0
	for _, img := range out.Images {
		resourceID := aws.ToString(img.ImageId)
		if resourceID == "" {
			continue
		}
		tagMap := toTagMap(img.Tags)
		scanned++
		record, ok := s.orphanImageRecord(resourceID, tagMap, deletionOrderImageAMI)
		if ok {
			if name := aws.ToString(img.Name); name != "" {
				record.Name = name
			}
			records = append(records, record)
		}
	}

	return records, scanned, nil
}

func (s *Scanner) orphanImageRecord(resourceID string, tagMap map[string]string, deletionOrder int) (orphan.Record, bool) {
	imageID := resolveImageComponentID(tagMap)
	reason, orphaned := imageOrphanReason(imageID, resourceID, s.imageIDs)
	if !orphaned {
		return orphan.Record{}, false
	}

	return orphan.Record{
		Provider:      "aws",
		Region:        s.region,
		Service:       "ec2",
		ResourceType:  "ami",
		ResourceID:    resourceID,
		Name:          strings.TrimSpace(tagMap["Name"]),
		ComponentID:   imageID,
		Reason:        reason,
		DeletionOrder: deletionOrder,
		Tags:          tagMap,
	}, true
}

// resolveImageComponentID returns the LVX image component ID from AMI tags.
func resolveImageComponentID(tagMap map[string]string) string {
	return strings.TrimSpace(awstags.TagValue(tagMap, "image_id"))
}

// imageOrphanReason reports whether an AMI is orphaned.
// known may contain state image component IDs and/or AMI IDs (ami-*).
func imageOrphanReason(componentID, amiID string, known map[string]struct{}) (orphan.Reason, bool) {
	if componentID != "" {
		if _, ok := known[componentID]; ok {
			return "", false
		}
	}
	if amiID != "" {
		if _, ok := known[amiID]; ok {
			return "", false
		}
	}
	if componentID == "" {
		return orphan.ReasonMissingImageIDTag, true
	}
	return orphan.ReasonImageIDNotInState, true
}
