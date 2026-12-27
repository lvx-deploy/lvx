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

	"lvx-deploy/internal/cloudbootstrap"
	"lvx-deploy/internal/defaults"
	"lvx-deploy/internal/deploy/providers/aws/ecrrepo"
	"lvx-deploy/internal/deploy/providers/aws/pullthrough"
	"lvx-deploy/internal/runtimecache"

	"github.com/aws/aws-sdk-go-v2/service/ecr"
)

func (d *ShellDeleteDeployer) deleteRuntimePullThroughCache(ctx context.Context) error {
	projectID := strings.TrimSpace(d.projectID)
	if projectID == "" && d.stateProj != nil {
		projectID = strings.TrimSpace(d.stateProj.ID)
	}
	if projectID == "" || d.provider == nil {
		return nil
	}

	ecrClient, err := d.newECRClient()
	if err != nil {
		return err
	}

	if d.stateProj == nil || d.stateProj.Provider.AWS == nil {
		return fmt.Errorf("project AWS account is required for runtime cache cleanup")
	}
	account := d.stateProj.Provider.AWS.AccountID
	if cloudbootstrap.BootstrapTemplateIsCurrent(cloudbootstrap.BootstrapBindingFromState(*d.stateProj)) {
		// The bootstrap stack removes the template using the operator session.
		if _, err := pullthrough.FindOwnedTemplate(ctx, ecrClient, account, projectID); err != nil {
			return err
		}
	}
	repos, err := runtimecache.ListRepositories(ctx, ecrClient, projectID)
	if err != nil {
		return err
	}
	for _, name := range repos {
		if err := ecrrepo.DeleteForRegistry(ctx, ecrClient, account, name); err != nil {
			return err
		}
	}

	return pullthrough.DeleteRuleForRegistry(ctx, ecrClient, account, defaults.RuntimePullThroughCacheRulePrefix(projectID))
}

func (d *ShellDeleteDeployer) newECRClient() (*ecr.Client, error) {
	if d.region == "" {
		return nil, fmt.Errorf("region is required for project shell delete")
	}
	return ecr.NewFromConfig(d.provider.config, func(opts *ecr.Options) {
		opts.Region = d.region
	}), nil
}
