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
	"lvx-deploy/internal/deploy/providers/aws/artifacts"
	"lvx-deploy/internal/orphan"
	"lvx-deploy/internal/types/common"
)

// scanModelTaskPrefixes lists .lvx-deploy/tasks/model/<mdl-*>/ scratch prefixes.
// READY models are not in the task claim set, so leftover task prefixes surface
// as ReasonStaleStagingTask when the model is still in state.
func (s *Scanner) scanModelTaskPrefixes(ctx context.Context) ([]orphan.Record, int, error) {
	return s.scanUnclaimedTaskPrefixes(
		ctx,
		defaults.AWSControlPrefix+"tasks/model/",
		s.modelTaskIDs,
		s.modelIDs,
		ResourceTypeModelS3Task,
		orphan.ReasonModelNotInState,
		deletionOrderModelS3Task,
		common.ComponentKindModel,
	)
}

// scanImageTaskPrefixes lists .lvx-deploy/tasks/image/<img-*>/ scratch prefixes.
func (s *Scanner) scanImageTaskPrefixes(ctx context.Context) ([]orphan.Record, int, error) {
	return s.scanUnclaimedTaskPrefixes(
		ctx,
		defaults.AWSControlPrefix+"tasks/image/",
		s.imageTaskIDs,
		s.imageIDs,
		ResourceTypeImageS3Task,
		orphan.ReasonImageIDNotInState,
		deletionOrderImageS3Task,
		common.ComponentKindImage,
	)
}

func (s *Scanner) scanUnclaimedTaskPrefixes(
	ctx context.Context,
	parent string,
	taskClaimed map[string]struct{},
	deliverableClaimed map[string]struct{},
	resourceType string,
	notInStateReason orphan.Reason,
	deletionOrder int,
	kind common.ComponentKind,
) ([]orphan.Record, int, error) {
	bucket := strings.TrimSpace(s.project.StorageBucket)
	if bucket == "" {
		return nil, 0, nil
	}

	prefixes, err := s.listChildPrefixes(ctx, bucket, parent)
	if err != nil {
		return nil, 0, fmt.Errorf("listing task prefixes under %s in bucket %s: %w", parent, bucket, err)
	}

	records := make([]orphan.Record, 0)
	scanned := 0
	for _, prefix := range prefixes {
		scanned++
		id := childIDFromPrefix(prefix, parent)
		if id == "" {
			continue
		}
		if _, ok := taskClaimed[id]; ok {
			continue
		}
		reason := notInStateReason
		if _, inState := deliverableClaimed[id]; inState {
			reason = orphan.ReasonStaleStagingTask
		}
		taskPrefix := artifacts.TaskPrefix(kind, id)
		if taskPrefix == "" {
			taskPrefix = prefix
		}
		records = append(records, orphan.Record{
			Provider:      "aws",
			Region:        s.region,
			Service:       "s3",
			ResourceType:  resourceType,
			ResourceID:    fmt.Sprintf("s3://%s/%s", bucket, taskPrefix),
			Name:          prefix,
			ComponentID:   id,
			Reason:        reason,
			DeletionOrder: deletionOrder,
		})
	}
	return records, scanned, nil
}
