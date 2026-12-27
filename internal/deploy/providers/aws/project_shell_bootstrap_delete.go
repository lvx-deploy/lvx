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
	"time"

	"lvx-deploy/internal/cloudbootstrap"
	"lvx-deploy/internal/types/state"
)

func (d *ShellDeleteDeployer) deleteBootstrapStack(ctx context.Context) error {
	stackName := strings.TrimSpace(d.bootstrapStackName)
	if stackName == "" {
		return nil
	}
	if d.region == "" {
		return fmt.Errorf("region is required to delete bootstrap stack")
	}

	deleter := d.bootstrapStackDeleter
	if deleter == nil {
		deleter = cloudbootstrap.NewCFNStackDeleter()
	}

	if err := deleter.DeleteBootstrapStack(ctx, cloudbootstrap.StackDeleteRequest{
		StackName: stackName,
		Region:    d.region,
		Profile:   d.profile,
		Timeout:   15 * time.Minute,
	}); err != nil {
		return fmt.Errorf("failed to delete bootstrap stack %s: %w", stackName, err)
	}
	return nil
}

func clearBootstrapState(stateProj *state.Project) {
	if stateProj == nil || stateProj.Provider.AWS == nil {
		return
	}
	awsState := stateProj.Provider.AWS
	awsState.BootstrapStackName = ""
	awsState.BootstrapTemplateVersion = ""
	awsState.AutomationRoleARN = ""
	awsState.OperatorRoleARNs = nil
	awsState.SessionRoleARN = ""
	awsState.SessionInstanceProfileARN = ""
}
