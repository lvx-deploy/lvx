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
	"context"

	deploymeta "lvx-deploy/internal/deploy/deployment"
)

// PollTargetHealth returns a snapshot of target group health for bootstrap watch UI.
func PollTargetHealth(ctx context.Context, elbv2Client TargetHealthAPI, tgARN string) (deploymeta.ServiceTargetHealthSnapshot, error) {
	snapshot, err := describeTargetHealth(ctx, elbv2Client, tgARN)
	if err != nil {
		return deploymeta.ServiceTargetHealthSnapshot{}, err
	}
	return deploymeta.ServiceTargetHealthSnapshot{
		Healthy:               snapshot.healthy,
		Total:                 snapshot.total,
		Summary:               snapshot.summary,
		RawSummary:            snapshot.rawSummary,
		InstanceIDs:           snapshot.instanceIDs,
		UnusedCount:           snapshot.unusedCount,
		UnhealthyFailedChecks: snapshot.unhealthyFailedChecks,
	}, nil
}
