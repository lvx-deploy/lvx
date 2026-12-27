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

package service

import (
	"errors"
	"testing"

	"lvx-deploy/internal/types"
)

func TestIsTransientAPIError(t *testing.T) {
	t.Parallel()

	iamTimeout := errors.New(`operation error IAM: GetRole, exceeded maximum number of attempts, 3, https response error StatusCode: 0, RequestID: , request send failed, Post "https://iam.amazonaws.com/": dial tcp 44.216.186.86:443: i/o timeout`)
	if !isTransientAPIError(iamTimeout) {
		t.Fatal("expected IAM dial timeout to be transient")
	}

	accessDenied := errors.New("operation error IAM: GetRole, https response error StatusCode: 403, api error AccessDenied")
	if isTransientAPIError(accessDenied) {
		t.Fatal("expected AccessDenied not to be transient")
	}
}

func TestApplyBootstrapFinalizeReadiness(t *testing.T) {
	t.Parallel()

	readiness := map[string]bool{
		types.StepAWSServiceIAMCreate:                   true,
		types.StepAWSServiceLogsCreate:                  true,
		types.StepAWSServiceUsageLogsReconcile:          true,
		types.StepAWSServiceSGCreate:                    true,
		types.StepAWSServiceTGCreate:                    true,
		types.StepAWSServiceCreateLT:                    true,
		types.StepAWSServiceCreateASG:                   true,
		types.StepAWSServiceCreateASGScalingPolicy:      true,
		types.StepAWSServiceBootstrapListenerRuleCreate: true,
		types.StepAWSServiceWaitInstance:                false,
		types.StepAWSServiceWaitReady:                   false,
		types.StepAWSServiceDeployComplete:              false,
	}
	applyBootstrapFinalizeReadiness(readiness)
	if !readiness[types.StepAWSServiceWaitInstance] || !readiness[types.StepAWSServiceWaitReady] {
		t.Fatal("expected bootstrap finalize to mark wait steps ready")
	}
	if !readiness[types.StepAWSServiceDeployComplete] {
		t.Fatal("expected deploy complete when provision steps are ready")
	}
}
