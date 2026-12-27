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
	"strings"

	awssdk "github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/ecr"
	ecrtypes "github.com/aws/aws-sdk-go-v2/service/ecr/types"
)

const maxECRRulePrefixLen = 30

// RuleConfig holds inputs for reconciling an ECR pull-through cache rule.
type RuleConfig struct {
	Prefix         string
	UpstreamURL    string
	CredentialsARN string
	// RefreshCredentials updates an existing rule even when CredentialArn is unchanged.
	// ECR reads upstream credentials when the rule is created or updated, not when the
	// Secrets Manager value is replaced in place.
	RefreshCredentials bool
}

// API is the ECR subset used to reconcile pull-through cache rules.
type API interface {
	DescribePullThroughCacheRules(ctx context.Context, params *ecr.DescribePullThroughCacheRulesInput, optFns ...func(*ecr.Options)) (*ecr.DescribePullThroughCacheRulesOutput, error)
	CreatePullThroughCacheRule(ctx context.Context, params *ecr.CreatePullThroughCacheRuleInput, optFns ...func(*ecr.Options)) (*ecr.CreatePullThroughCacheRuleOutput, error)
	UpdatePullThroughCacheRule(ctx context.Context, params *ecr.UpdatePullThroughCacheRuleInput, optFns ...func(*ecr.Options)) (*ecr.UpdatePullThroughCacheRuleOutput, error)
	DeletePullThroughCacheRule(ctx context.Context, params *ecr.DeletePullThroughCacheRuleInput, optFns ...func(*ecr.Options)) (*ecr.DeletePullThroughCacheRuleOutput, error)
}

// DeleteRule removes the ECR pull-through cache rule for prefix when present.
func DeleteRule(ctx context.Context, client API, prefix string) error {
	return DeleteRuleForRegistry(ctx, client, "", prefix)
}

// RuleDeleteAPI is the subset needed to remove a pull-through rule.
type RuleDeleteAPI interface {
	DeletePullThroughCacheRule(context.Context, *ecr.DeletePullThroughCacheRuleInput, ...func(*ecr.Options)) (*ecr.DeletePullThroughCacheRuleOutput, error)
}

// DeleteRuleForRegistry removes a rule from the specified account registry.
// An empty registry ID selects the current account.
func DeleteRuleForRegistry(ctx context.Context, client RuleDeleteAPI, registryID, prefix string) error {
	prefix = strings.TrimSpace(prefix)
	if prefix == "" || client == nil {
		return nil
	}
	if len(prefix) > maxECRRulePrefixLen {
		return fmt.Errorf("pull-through cache rule prefix %q exceeds AWS maximum length of %d", prefix, maxECRRulePrefixLen)
	}
	input := &ecr.DeletePullThroughCacheRuleInput{EcrRepositoryPrefix: awssdk.String(prefix)}
	if registryID != "" {
		input.RegistryId = awssdk.String(registryID)
	}
	_, err := client.DeletePullThroughCacheRule(ctx, input)
	if err != nil {
		if IsNotFoundError(err) {
			return nil
		}
		var notFound *ecrtypes.PullThroughCacheRuleNotFoundException
		if errors.As(err, &notFound) {
			return nil
		}
		return fmt.Errorf("failed to delete ECR pull-through cache rule %q: %w", prefix, err)
	}
	return nil
}

// EnsureRule creates or reconciles an ECR pull-through cache rule for the given prefix.
// When a rule already exists but its CredentialArn drifts from cfg.CredentialsARN, the rule
// is updated in place. RefreshCredentials also updates the rule when the ARN is unchanged
// so ECR reloads a replaced secret value.
func EnsureRule(ctx context.Context, client API, cfg RuleConfig) error {
	if cfg.Prefix == "" {
		return fmt.Errorf("pull-through cache prefix is required")
	}
	if len(cfg.Prefix) > maxECRRulePrefixLen {
		return fmt.Errorf("pull-through cache rule prefix %q exceeds AWS maximum length of %d", cfg.Prefix, maxECRRulePrefixLen)
	}
	if cfg.UpstreamURL == "" {
		return fmt.Errorf("pull-through cache upstream URL is required")
	}

	rule, err := findRule(ctx, client, cfg.Prefix)
	if err != nil {
		return err
	}
	if rule != nil {
		return reconcileExistingRule(ctx, client, cfg, rule)
	}

	createInput := &ecr.CreatePullThroughCacheRuleInput{
		EcrRepositoryPrefix: awssdk.String(cfg.Prefix),
		UpstreamRegistryUrl: awssdk.String(cfg.UpstreamURL),
	}
	if cfg.CredentialsARN != "" {
		createInput.CredentialArn = awssdk.String(cfg.CredentialsARN)
	}

	_, err = client.CreatePullThroughCacheRule(ctx, createInput)
	if err != nil {
		var ruleExists *ecrtypes.PullThroughCacheRuleAlreadyExistsException
		if errors.As(err, &ruleExists) {
			rule, findErr := findRule(ctx, client, cfg.Prefix)
			if findErr != nil {
				return findErr
			}
			if rule == nil {
				return fmt.Errorf("pull-through cache rule %q reported as existing but was not found", cfg.Prefix)
			}
			return reconcileExistingRule(ctx, client, cfg, rule)
		}
		return fmt.Errorf("failed to create ECR pull-through cache rule: %w", err)
	}
	return nil
}

func reconcileExistingRule(ctx context.Context, client API, cfg RuleConfig, rule *ecrtypes.PullThroughCacheRule) error {
	currentARN := strings.TrimSpace(awssdk.ToString(rule.CredentialArn))
	desiredARN := strings.TrimSpace(cfg.CredentialsARN)
	if desiredARN == "" {
		return nil
	}
	if credentialARNsMatch(desiredARN, currentARN) && !cfg.RefreshCredentials {
		return nil
	}

	_, err := client.UpdatePullThroughCacheRule(ctx, &ecr.UpdatePullThroughCacheRuleInput{
		EcrRepositoryPrefix: awssdk.String(cfg.Prefix),
		CredentialArn:       awssdk.String(desiredARN),
	})
	if err != nil {
		return fmt.Errorf("failed to update ECR pull-through cache rule credentials: %w", err)
	}
	return nil
}

func findRule(ctx context.Context, client API, prefix string) (*ecrtypes.PullThroughCacheRule, error) {
	out, err := client.DescribePullThroughCacheRules(ctx, &ecr.DescribePullThroughCacheRulesInput{
		EcrRepositoryPrefixes: []string{prefix},
	})
	if err != nil {
		if IsNotFoundError(err) {
			return nil, nil
		}
		return nil, fmt.Errorf("failed to describe ECR pull-through cache rules: %w", err)
	}
	if out == nil {
		return nil, nil
	}
	for i := range out.PullThroughCacheRules {
		rule := &out.PullThroughCacheRules[i]
		if awssdk.ToString(rule.EcrRepositoryPrefix) == prefix {
			return rule, nil
		}
	}
	return nil, nil
}

func credentialARNsMatch(want, have string) bool {
	return strings.TrimSpace(want) == strings.TrimSpace(have)
}

// IsNotFoundError reports whether err indicates the pull-through cache rule was not found.
func IsNotFoundError(err error) bool {
	if err == nil {
		return false
	}
	var notFound *ecrtypes.PullThroughCacheRuleNotFoundException
	if errors.As(err, &notFound) {
		return true
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "pullthrough") && strings.Contains(msg, "not found")
}
