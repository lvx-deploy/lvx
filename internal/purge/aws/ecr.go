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

	"lvx-deploy/internal/awsapierr"
	"lvx-deploy/internal/defaults"
	"lvx-deploy/internal/deploy/providers/aws/ecrrepo"
	"lvx-deploy/internal/deploy/providers/aws/pullthrough"
	purgecore "lvx-deploy/internal/purge"
	"lvx-deploy/internal/runtimecache"

	sdk "github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/aws/arn"
	"github.com/aws/aws-sdk-go-v2/service/ecr"
)

type ECRAPI interface {
	pullthrough.TemplateDeleter
	ecrrepo.API
	DescribeRepositories(context.Context, *ecr.DescribeRepositoriesInput, ...func(*ecr.Options)) (*ecr.DescribeRepositoriesOutput, error)
	DescribePullThroughCacheRules(context.Context, *ecr.DescribePullThroughCacheRulesInput, ...func(*ecr.Options)) (*ecr.DescribePullThroughCacheRulesOutput, error)
	DeletePullThroughCacheRule(context.Context, *ecr.DeletePullThroughCacheRuleInput, ...func(*ecr.Options)) (*ecr.DeletePullThroughCacheRuleOutput, error)
}

func DeleteRuntimeTemplate(ctx context.Context, client pullthrough.TemplateDeleter, scope purgecore.Scope, prefix string) error {
	if scope.Region == "" || client == nil {
		return fmt.Errorf("verified ECR scope and client are required")
	}
	if prefix != defaults.RuntimePullThroughCacheRulePrefix(scope.ProjectID) {
		return fmt.Errorf("template prefix is outside the reviewed project")
	}
	return pullthrough.DeleteOwnedTemplate(ctx, client, scope.AccountID, scope.ProjectID)
}

// DeleteRuntimeRepository removes an explicitly reviewed project cache after
// checking its exact name, registry, region and returned ARN. Force removes
// all cached images, which are part of the reviewed repository target.
func DeleteRuntimeRepository(ctx context.Context, client interface {
	ecrrepo.API
	runtimecache.ECRRepositoryLister
}, scope purgecore.Scope, name string) error {
	if client == nil || scope.AccountID == "" || scope.Region == "" || scope.ProjectID == "" {
		return fmt.Errorf("verified ECR scope and client are required")
	}
	prefix := defaults.RuntimePullThroughCachePrefix(scope.ProjectID) + "/"
	if !strings.HasPrefix(name, prefix) || len(name) == len(prefix) {
		return fmt.Errorf("repository %q is outside the project runtime cache", name)
	}
	out, err := client.DescribeRepositories(ctx, &ecr.DescribeRepositoriesInput{RegistryId: sdk.String(scope.AccountID), RepositoryNames: []string{name}})
	if awsapierr.HasCode(err, "RepositoryNotFoundException") {
		return nil
	}
	if err != nil {
		return fmt.Errorf("describe runtime cache repository %s: %w", name, err)
	}
	if out == nil || len(out.Repositories) != 1 {
		return fmt.Errorf("cannot verify runtime cache repository %s", name)
	}
	repo := out.Repositories[0]
	parsed, parseErr := arn.Parse(sdk.ToString(repo.RepositoryArn))
	if parseErr != nil || parsed.Service != "ecr" || parsed.Region != scope.Region || parsed.AccountID != scope.AccountID || parsed.Resource != "repository/"+name || sdk.ToString(repo.RegistryId) != scope.AccountID || sdk.ToString(repo.RepositoryName) != name {
		return fmt.Errorf("runtime cache repository %s does not match the reviewed AWS scope", name)
	}
	return ecrrepo.DeleteForRegistry(ctx, client, scope.AccountID, name)
}

// DeleteRuntimeRule accepts only the exact project-specific rule prefix.
func DeleteRuntimeRule(ctx context.Context, client interface {
	pullthrough.RuleDeleteAPI
	DescribePullThroughCacheRules(context.Context, *ecr.DescribePullThroughCacheRulesInput, ...func(*ecr.Options)) (*ecr.DescribePullThroughCacheRulesOutput, error)
}, scope purgecore.Scope, prefix string) error {
	if client == nil || scope.AccountID == "" || scope.Region == "" || scope.ProjectID == "" {
		return fmt.Errorf("verified ECR scope and client are required")
	}
	if prefix != defaults.RuntimePullThroughCacheRulePrefix(scope.ProjectID) {
		return fmt.Errorf("pull-through rule %q is outside the project", prefix)
	}
	out, err := client.DescribePullThroughCacheRules(ctx, &ecr.DescribePullThroughCacheRulesInput{RegistryId: sdk.String(scope.AccountID), EcrRepositoryPrefixes: []string{prefix}})
	if awsapierr.HasCode(err, "PullThroughCacheRuleNotFoundException") {
		return nil
	}
	if err != nil {
		return fmt.Errorf("describe project cache rule: %w", err)
	}
	if out == nil || len(out.PullThroughCacheRules) != 1 || sdk.ToString(out.PullThroughCacheRules[0].EcrRepositoryPrefix) != prefix || sdk.ToString(out.PullThroughCacheRules[0].RegistryId) != scope.AccountID {
		return fmt.Errorf("cannot verify project cache rule %s", prefix)
	}
	return pullthrough.DeleteRuleForRegistry(ctx, client, scope.AccountID, prefix)
}
