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

package e2e

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"lvx-deploy/internal/repository"
	"lvx-deploy/internal/types/common"
)

// cleanupWorkloadProject attempts teardown even if the baseline audit fails.
// Exact resource identities are required for the final direct absence proof.
// It never includes command output or account details in its returned error.
func cleanupWorkloadProject(ctx context.Context, h *TestHelper, repo *repository.ProjectRepository, runner liveProcessRunner, scope liveInventoryScope, accountID string, image concurrentImageIdentity, service concurrentServiceIdentity) error {
	target := liveCleanupTarget{ProjectID: scope.ProjectID, Kind: common.ComponentKindProject, ComponentID: scope.ProjectID}
	if err := target.validate(); err != nil {
		return fmt.Errorf("cleanup requires an acknowledged project")
	}
	if !liveAWSAccountIDPattern.MatchString(accountID) || scope.Profile == "" {
		return fmt.Errorf("cleanup requires the acknowledged account and profile")
	}
	var problems error
	auditCtx, auditCancel := context.WithTimeout(ctx, 2*time.Minute)
	baseline := h.RunLiveContext(auditCtx, "project", "audit")
	auditCancel()
	problems = errors.Join(problems, checkWorkloadAudit("pre-teardown", baseline))
	if err := modelDiversityCleanupAction(h, repo)(ctx, target); err != nil {
		return errors.Join(problems, fmt.Errorf("cascade teardown did not complete"))
	}
	return errors.Join(problems, verifyWorkloadCleanup(ctx, h, runner, scope, accountID, image, service))
}

func verifyWorkloadCleanup(ctx context.Context, h *TestHelper, runner liveProcessRunner, scope liveInventoryScope, accountID string, image concurrentImageIdentity, service concurrentServiceIdentity) error {
	var problems error
	postAuditCtx, postAuditCancel := context.WithTimeout(ctx, 2*time.Minute)
	audit := h.RunLiveContext(postAuditCtx, "project", "audit")
	postAuditCancel()
	problems = errors.Join(problems, checkWorkloadAudit("post-teardown", audit))
	if image.AMI != "" && len(image.SnapshotIDs) > 0 && service.ASGName != "" && service.TargetGroupARN != "" {
		if err := waitForModelDiversityCloudAbsence(ctx, runner, scope, image, service); err != nil {
			problems = errors.Join(problems, fmt.Errorf("direct resource absence was not established"))
		}
	} else {
		// Early provisioning failures may not have produced exact artifact IDs.
		// Preserve the failure and use read-only scoped discovery after teardown.
		preview := h.RunLiveContext(ctx, "aws", "purge", "--dry-run", "--project-id", scope.ProjectID, "--account-id", accountID, "--region", scope.Region, "--aws-profile", scope.Profile)
		if preview.ExitCode != 0 || !strings.Contains(preview.Output, "No candidates found by the checks performed") {
			problems = errors.Join(problems, fmt.Errorf("scoped post-teardown discovery was not empty"))
		}
	}
	return problems
}
