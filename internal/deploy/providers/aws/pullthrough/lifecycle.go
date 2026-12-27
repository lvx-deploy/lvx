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

package pullthrough

import (
	"context"
	"errors"
	"fmt"
	"regexp"

	"lvx-deploy/internal/defaults"
	"strings"

	"lvx-deploy/internal/runtimecache"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/aws/arn"
	"github.com/aws/aws-sdk-go-v2/service/ecr"
	ecrtypes "github.com/aws/aws-sdk-go-v2/service/ecr/types"
)

// TemplateReader is the read-only ECR interface used to inspect creation templates.
type TemplateReader interface {
	DescribeRepositoryCreationTemplates(context.Context, *ecr.DescribeRepositoryCreationTemplatesInput, ...func(*ecr.Options)) (*ecr.DescribeRepositoryCreationTemplatesOutput, error)
}

var (
	projectIDPattern = regexp.MustCompile(`^prj-[a-z0-9]{8}$`)
	accountIDPattern = regexp.MustCompile(`^[0-9]{12}$`)
)

// InspectTemplate checks for templates that would conflict with project cache ownership.
func InspectTemplate(ctx context.Context, client TemplateReader, account, prefix, projectID string) (*ecrtypes.RepositoryCreationTemplate, error) {
	return inspectTemplate(ctx, client, account, prefix, projectID, true)
}

// FindOwnedTemplate checks only the exact template, for project cleanup.
func FindOwnedTemplate(ctx context.Context, client TemplateReader, account, projectID string) (*ecrtypes.RepositoryCreationTemplate, error) {
	return inspectTemplate(ctx, client, account, defaults.RuntimePullThroughCacheRulePrefix(projectID), projectID, false)
}

func inspectTemplate(ctx context.Context, client TemplateReader, account, prefix, projectID string, checkOverlap bool) (*ecrtypes.RepositoryCreationTemplate, error) {
	if client == nil || !accountIDPattern.MatchString(account) || !projectIDPattern.MatchString(projectID) || prefix != defaults.RuntimePullThroughCacheRulePrefix(projectID) {
		return nil, fmt.Errorf("valid ECR account and project cache prefix are required")
	}
	var next *string
	var exact *ecrtypes.RepositoryCreationTemplate
	input := &ecr.DescribeRepositoryCreationTemplatesInput{}
	if !checkOverlap {
		input.Prefixes = []string{prefix}
	}
	seen := map[string]bool{}
	for {
		input.NextToken = next
		out, err := client.DescribeRepositoryCreationTemplates(ctx, input)
		if err != nil {
			return nil, fmt.Errorf("describe ECR repository creation templates: %w", err)
		}
		if out == nil || aws.ToString(out.RegistryId) != account {
			return nil, fmt.Errorf("ECR template registry does not match project account")
		}
		for i := range out.RepositoryCreationTemplates {
			t := out.RepositoryCreationTemplates[i]
			name := aws.ToString(t.Prefix)
			applies := false
			for _, mode := range t.AppliedFor {
				if mode == ecrtypes.RCTAppliedForPullThroughCache {
					applies = true
				}
			}
			if name == prefix {
				if exact != nil {
					return nil, fmt.Errorf("duplicate ECR repository creation template %q", name)
				}
				if err := verifyTemplate(t, projectID); err != nil {
					return nil, err
				}
				exact = &t
			} else if checkOverlap && applies && (name == "ROOT" || strings.HasPrefix(prefix, name+"/") || strings.HasPrefix(name, prefix+"/")) {
				return nil, fmt.Errorf("ECR repository creation template %q overlaps project cache prefix %q; review creation templates in ECR", name, prefix)
			}
		}
		if out.NextToken == nil {
			break
		}
		if seen[aws.ToString(out.NextToken)] {
			return nil, fmt.Errorf("ECR repeated a pagination token")
		}
		seen[aws.ToString(out.NextToken)] = true
		next = out.NextToken
	}
	return exact, nil
}

func templateDescription(projectID string) string {
	return "LVX Deploy runtime cache for " + projectID
}

func verifyTemplate(t ecrtypes.RepositoryCreationTemplate, projectID string) error {
	name := aws.ToString(t.Prefix)
	defaultEncryption := t.EncryptionConfiguration == nil ||
		((t.EncryptionConfiguration.EncryptionType == "" || t.EncryptionConfiguration.EncryptionType == ecrtypes.EncryptionTypeAes256) &&
			aws.ToString(t.EncryptionConfiguration.KmsKey) == "")
	if aws.ToString(t.Description) != templateDescription(projectID) ||
		len(t.AppliedFor) != 1 || t.AppliedFor[0] != ecrtypes.RCTAppliedForPullThroughCache ||
		aws.ToString(t.CustomRoleArn) != "" || aws.ToString(t.RepositoryPolicy) != "" ||
		len(t.ResourceTags) != 0 || len(t.ImageTagMutabilityExclusionFilters) != 0 ||
		(t.ImageTagMutability != "" && t.ImageTagMutability != ecrtypes.ImageTagMutabilityMutable) || !defaultEncryption {
		return fmt.Errorf("ECR repository creation template %q conflicts with project cache; review its ownership and settings in ECR", name)
	}
	if policy := aws.ToString(t.LifecyclePolicy); strings.TrimSpace(policy) != "" {
		match, err := runtimecache.LifecyclePolicyMatches(policy)
		if err != nil || !match {
			return fmt.Errorf("ECR repository creation template %q has a conflicting lifecycle policy; review it in ECR", name)
		}
	}
	return nil
}

// LifecycleReader inspects project cache repositories and lifecycle policies.
type LifecycleReader interface {
	DescribeRepositories(context.Context, *ecr.DescribeRepositoriesInput, ...func(*ecr.Options)) (*ecr.DescribeRepositoriesOutput, error)
	GetLifecyclePolicy(context.Context, *ecr.GetLifecyclePolicyInput, ...func(*ecr.Options)) (*ecr.GetLifecyclePolicyOutput, error)
}

// InspectRepositories returns caches that do not yet have a lifecycle policy.
// It rejects foreign policy documents before any caller performs mutations.
func InspectRepositories(ctx context.Context, client LifecycleReader, account, region, projectID string) ([]string, error) {
	if client == nil || !projectIDPattern.MatchString(projectID) || !accountIDPattern.MatchString(account) || strings.TrimSpace(region) == "" {
		return nil, fmt.Errorf("valid ECR account, region and project ID are required")
	}
	prefix := defaults.RuntimePullThroughCachePrefix(projectID) + "/"
	var missing []string
	var next *string
	seen := map[string]bool{}
	for {
		out, err := client.DescribeRepositories(ctx, &ecr.DescribeRepositoriesInput{RegistryId: aws.String(account), NextToken: next})
		if err != nil {
			return nil, fmt.Errorf("list ECR repositories: %w", err)
		}
		if out == nil {
			return nil, fmt.Errorf("empty ECR repository response")
		}
		for _, repo := range out.Repositories {
			name := aws.ToString(repo.RepositoryName)
			if !strings.HasPrefix(name, prefix) || len(name) <= len(prefix) {
				continue
			}
			arn, err := arn.Parse(aws.ToString(repo.RepositoryArn))
			if err != nil || arn.Service != "ecr" || arn.AccountID != account || arn.Region != region || arn.Resource != "repository/"+name || aws.ToString(repo.RegistryId) != account {
				return nil, fmt.Errorf("cannot verify ECR repository %q belongs to project account and region", name)
			}
			exists, hasPolicy, err := inspectRepositoryPolicy(ctx, client, account, name)
			if err != nil {
				return nil, err
			}
			if exists && !hasPolicy {
				missing = append(missing, name)
			}
		}
		if out.NextToken == nil {
			break
		}
		if seen[aws.ToString(out.NextToken)] {
			return nil, fmt.Errorf("ECR repeated a pagination token")
		}
		seen[aws.ToString(out.NextToken)] = true
		next = out.NextToken
	}
	return missing, nil
}

func inspectRepositoryPolicy(ctx context.Context, client LifecycleReader, account, name string) (exists, hasPolicy bool, err error) {
	input := &ecr.GetLifecyclePolicyInput{RegistryId: aws.String(account), RepositoryName: aws.String(name)}
	policy, err := client.GetLifecyclePolicy(ctx, input)
	var missingPolicy *ecrtypes.LifecyclePolicyNotFoundException
	var missingRepo *ecrtypes.RepositoryNotFoundException
	switch {
	case errors.As(err, &missingPolicy):
		return true, false, nil
	case errors.As(err, &missingRepo):
		return verifyMissingRepository(ctx, client, account, name)
	case err != nil:
		return false, false, fmt.Errorf("inspect lifecycle policy for %q: %w", name, err)
	}
	if policy == nil || aws.ToString(policy.RegistryId) != account || aws.ToString(policy.RepositoryName) != name {
		return false, false, fmt.Errorf("cannot verify lifecycle policy for %q", name)
	}
	match, err := runtimecache.LifecyclePolicyMatches(aws.ToString(policy.LifecyclePolicyText))
	if err != nil || !match {
		return true, true, fmt.Errorf("ECR repository %q has a conflicting lifecycle policy; review it in ECR", name)
	}
	return true, true, nil
}

func verifyMissingRepository(ctx context.Context, client LifecycleReader, account, name string) (bool, bool, error) {
	page, err := client.DescribeRepositories(ctx, &ecr.DescribeRepositoriesInput{RegistryId: aws.String(account), RepositoryNames: []string{name}})
	var missingRepo *ecrtypes.RepositoryNotFoundException
	if errors.As(err, &missingRepo) || (err == nil && page != nil && len(page.Repositories) == 0) {
		return false, false, nil
	}
	if err != nil {
		return false, false, fmt.Errorf("recheck ECR repository %q: %w", name, err)
	}
	return false, false, fmt.Errorf("ECR repository %q changed during policy inspection; retry deploy", name)
}

type lifecycleWriter interface {
	API
	TemplateReader
	LifecycleReader
	PutLifecyclePolicy(context.Context, *ecr.PutLifecyclePolicyInput, ...func(*ecr.Options)) (*ecr.PutLifecyclePolicyOutput, error)
}

// EnsureRuntimeCache verifies the bootstrap template, reconciles the pull-through
// rule, and installs lifecycle policies on existing project cache repositories.
func EnsureRuntimeCache(ctx context.Context, client lifecycleWriter, account, region, projectID string, rule RuleConfig) error {
	if err := CheckBootstrapTemplate(ctx, client, account, rule.Prefix, projectID); err != nil {
		return err
	}
	missing, err := InspectRepositories(ctx, client, account, region, projectID)
	if err != nil {
		return err
	}
	if err := EnsureRule(ctx, client, rule); err != nil {
		return err
	}
	for _, name := range missing {
		exists, hasPolicy, err := inspectRepositoryPolicy(ctx, client, account, name)
		if err != nil {
			return err
		}
		if !exists || hasPolicy {
			continue
		}
		_, err = client.PutLifecyclePolicy(ctx, &ecr.PutLifecyclePolicyInput{
			RegistryId: aws.String(account), RepositoryName: aws.String(name), LifecyclePolicyText: aws.String(runtimecache.LifecyclePolicy()),
		})
		var notFound *ecrtypes.RepositoryNotFoundException
		if err != nil {
			if errors.As(err, &notFound) {
				if _, _, err := verifyMissingRepository(ctx, client, account, name); err != nil {
					return err
				}
				continue
			}
			return fmt.Errorf("install ECR lifecycle policy for %q: %w", name, err)
		}
		exists, hasPolicy, err = inspectRepositoryPolicy(ctx, client, account, name)
		if err != nil {
			return err
		}
		if exists && !hasPolicy {
			return fmt.Errorf("ECR lifecycle policy for %q is not visible yet; retry deploy", name)
		}
	}
	return nil
}

// CheckBootstrapTemplate verifies the project template before cache pulls or adoption.
func CheckBootstrapTemplate(ctx context.Context, client TemplateReader, account, prefix, projectID string) error {
	current, err := InspectTemplate(ctx, client, account, prefix, projectID)
	if err != nil {
		return err
	}
	if current == nil || strings.TrimSpace(aws.ToString(current.LifecyclePolicy)) == "" {
		return fmt.Errorf("ECR repository template %q has no lifecycle policy; inspect the bootstrap stack and rerun `lvx project bootstrap` after resolving any drift", prefix)
	}
	return nil
}

// TemplateDeleter supports cleanup of the exact owned project template.
type TemplateDeleter interface {
	TemplateReader
	DeleteRepositoryCreationTemplate(context.Context, *ecr.DeleteRepositoryCreationTemplateInput, ...func(*ecr.Options)) (*ecr.DeleteRepositoryCreationTemplateOutput, error)
}

func DeleteOwnedTemplate(ctx context.Context, client TemplateDeleter, account, projectID string) error {
	current, err := FindOwnedTemplate(ctx, client, account, projectID)
	if err != nil || current == nil {
		return err
	}
	_, err = client.DeleteRepositoryCreationTemplate(ctx, &ecr.DeleteRepositoryCreationTemplateInput{Prefix: current.Prefix})
	var missing *ecrtypes.TemplateNotFoundException
	if err != nil && !errors.As(err, &missing) {
		return fmt.Errorf("delete ECR repository template %q: %w", aws.ToString(current.Prefix), err)
	}
	return nil
}
