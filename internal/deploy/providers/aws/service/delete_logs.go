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
	"fmt"
	"lvx-deploy/internal/awsapierr"
	"lvx-deploy/internal/deploy/providers/aws/loggroups"
)

// deleteServiceLogGroup removes the per-service CloudWatch log groups (operational and usage).
// Idempotent when the group is already absent.
func (d *Deployer) deleteServiceLogGroup(ctx context.Context) error {
	if err := d.deleteUsageLogGroup(ctx); err != nil {
		return err
	}

	groupName := d.state.LogGroupName
	if groupName == "" {
		groupName = d.serviceLogGroupName()
	}
	if groupName == "" {
		return nil
	}

	cwClient, err := d.logsClient()
	if err != nil {
		return err
	}

	err = loggroups.Delete(ctx, cwClient, groupName)
	if err != nil {
		if awsapierr.NotFound(err) {
			d.state.LogGroupName = ""
			return nil
		}
		return fmt.Errorf("failed to delete log group %q: %w", groupName, err)
	}

	d.state.LogGroupName = ""
	return nil
}
