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
	"testing"

	awssdk "github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/ecr"
	ecrtypes "github.com/aws/aws-sdk-go-v2/service/ecr/types"
)

type fakeECR struct {
	rules       []ecrtypes.PullThroughCacheRule
	created     []*ecr.CreatePullThroughCacheRuleInput
	updated     []*ecr.UpdatePullThroughCacheRuleInput
	createErr   error
	describeErr error
}

func (f *fakeECR) DescribePullThroughCacheRules(_ context.Context, params *ecr.DescribePullThroughCacheRulesInput, _ ...func(*ecr.Options)) (*ecr.DescribePullThroughCacheRulesOutput, error) {
	if f.describeErr != nil {
		return nil, f.describeErr
	}
	prefix := params.EcrRepositoryPrefixes[0]
	var matched []ecrtypes.PullThroughCacheRule
	for _, rule := range f.rules {
		if awssdk.ToString(rule.EcrRepositoryPrefix) == prefix {
			matched = append(matched, rule)
		}
	}
	return &ecr.DescribePullThroughCacheRulesOutput{PullThroughCacheRules: matched}, nil
}

func (f *fakeECR) CreatePullThroughCacheRule(_ context.Context, params *ecr.CreatePullThroughCacheRuleInput, _ ...func(*ecr.Options)) (*ecr.CreatePullThroughCacheRuleOutput, error) {
	if f.createErr != nil {
		return nil, f.createErr
	}
	f.created = append(f.created, params)
	f.rules = append(f.rules, ecrtypes.PullThroughCacheRule{
		EcrRepositoryPrefix: params.EcrRepositoryPrefix,
		UpstreamRegistryUrl: params.UpstreamRegistryUrl,
		CredentialArn:       params.CredentialArn,
	})
	return &ecr.CreatePullThroughCacheRuleOutput{}, nil
}

func (f *fakeECR) UpdatePullThroughCacheRule(_ context.Context, params *ecr.UpdatePullThroughCacheRuleInput, _ ...func(*ecr.Options)) (*ecr.UpdatePullThroughCacheRuleOutput, error) {
	f.updated = append(f.updated, params)
	for i := range f.rules {
		if awssdk.ToString(f.rules[i].EcrRepositoryPrefix) == awssdk.ToString(params.EcrRepositoryPrefix) {
			f.rules[i].CredentialArn = params.CredentialArn
			break
		}
	}
	return &ecr.UpdatePullThroughCacheRuleOutput{}, nil
}

func (f *fakeECR) DeletePullThroughCacheRule(_ context.Context, params *ecr.DeletePullThroughCacheRuleInput, _ ...func(*ecr.Options)) (*ecr.DeletePullThroughCacheRuleOutput, error) {
	prefix := awssdk.ToString(params.EcrRepositoryPrefix)
	var kept []ecrtypes.PullThroughCacheRule
	for _, rule := range f.rules {
		if awssdk.ToString(rule.EcrRepositoryPrefix) != prefix {
			kept = append(kept, rule)
		}
	}
	f.rules = kept
	return &ecr.DeletePullThroughCacheRuleOutput{}, nil
}

func TestEnsureRuleCreatesWhenMissing(t *testing.T) {
	client := &fakeECR{}
	cfg := RuleConfig{
		Prefix:         "lvx-deploy/runtimes/docker-hub",
		UpstreamURL:    "registry-1.docker.io",
		CredentialsARN: "arn:secret:new",
	}
	if err := EnsureRule(context.Background(), client, cfg); err != nil {
		t.Fatalf("EnsureRule: %v", err)
	}
	if len(client.created) != 1 {
		t.Fatalf("created = %d", len(client.created))
	}
	if awssdk.ToString(client.created[0].CredentialArn) != cfg.CredentialsARN {
		t.Fatalf("credential arn = %q", awssdk.ToString(client.created[0].CredentialArn))
	}
}

func TestEnsureRuleNoOpWhenARNMatches(t *testing.T) {
	client := &fakeECR{
		rules: []ecrtypes.PullThroughCacheRule{{
			EcrRepositoryPrefix: awssdk.String("lvx-deploy/runtimes/docker-hub"),
			CredentialArn:       awssdk.String("arn:secret:current"),
		}},
	}
	cfg := RuleConfig{
		Prefix:         "lvx-deploy/runtimes/docker-hub",
		UpstreamURL:    "registry-1.docker.io",
		CredentialsARN: "arn:secret:current",
	}
	if err := EnsureRule(context.Background(), client, cfg); err != nil {
		t.Fatalf("EnsureRule: %v", err)
	}
	if len(client.updated) != 0 {
		t.Fatal("expected no update")
	}
}

func TestEnsureRuleRefreshesWhenCredentialChanges(t *testing.T) {
	client := &fakeECR{
		rules: []ecrtypes.PullThroughCacheRule{{
			EcrRepositoryPrefix: awssdk.String("lvx-deploy/runtimes/docker-hub"),
			CredentialArn:       awssdk.String("arn:secret:current"),
		}},
	}
	cfg := RuleConfig{
		Prefix:             "lvx-deploy/runtimes/docker-hub",
		UpstreamURL:        "registry-1.docker.io",
		CredentialsARN:     "arn:secret:current",
		RefreshCredentials: true,
	}
	if err := EnsureRule(context.Background(), client, cfg); err != nil {
		t.Fatalf("EnsureRule: %v", err)
	}
	if len(client.updated) != 1 {
		t.Fatalf("updated = %d", len(client.updated))
	}
	if awssdk.ToString(client.updated[0].CredentialArn) != cfg.CredentialsARN {
		t.Fatalf("updated arn = %q", awssdk.ToString(client.updated[0].CredentialArn))
	}
}

func TestEnsureRuleUpdatesWhenARNDrifts(t *testing.T) {
	client := &fakeECR{
		rules: []ecrtypes.PullThroughCacheRule{{
			EcrRepositoryPrefix: awssdk.String("lvx-deploy/runtimes/docker-hub"),
			CredentialArn:       awssdk.String("arn:secret:stale"),
		}},
	}
	cfg := RuleConfig{
		Prefix:         "lvx-deploy/runtimes/docker-hub",
		UpstreamURL:    "registry-1.docker.io",
		CredentialsARN: "arn:secret:current",
	}
	if err := EnsureRule(context.Background(), client, cfg); err != nil {
		t.Fatalf("EnsureRule: %v", err)
	}
	if len(client.updated) != 1 {
		t.Fatalf("updated = %d", len(client.updated))
	}
	if awssdk.ToString(client.updated[0].CredentialArn) != cfg.CredentialsARN {
		t.Fatalf("updated arn = %q", awssdk.ToString(client.updated[0].CredentialArn))
	}
}

func TestEnsureRuleReconcilesAfterAlreadyExists(t *testing.T) {
	client := &fakeECR{
		rules: []ecrtypes.PullThroughCacheRule{{
			EcrRepositoryPrefix: awssdk.String("lvx-deploy/runtimes/docker-hub"),
			CredentialArn:       awssdk.String("arn:secret:stale"),
		}},
		createErr: &ecrtypes.PullThroughCacheRuleAlreadyExistsException{},
	}
	cfg := RuleConfig{
		Prefix:         "lvx-deploy/runtimes/docker-hub",
		UpstreamURL:    "registry-1.docker.io",
		CredentialsARN: "arn:secret:current",
	}
	if err := EnsureRule(context.Background(), client, cfg); err != nil {
		t.Fatalf("EnsureRule: %v", err)
	}
	if len(client.updated) != 1 {
		t.Fatalf("updated = %d", len(client.updated))
	}
}

func TestIsNotFoundError(t *testing.T) {
	if !IsNotFoundError(errors.New("pullthrough cache rule not found")) {
		t.Fatal("expected not found")
	}
	if IsNotFoundError(errors.New("other")) {
		t.Fatal("expected false")
	}
}

func TestEnsureRuleRejectsOverlongPrefix(t *testing.T) {
	cfg := RuleConfig{
		Prefix:         "lvx-deploy/prj-efuy7c3q/runtimes/docker-hub",
		UpstreamURL:    "registry-1.docker.io",
		CredentialsARN: "arn:secret:new",
	}
	err := EnsureRule(context.Background(), &fakeECR{}, cfg)
	if err == nil {
		t.Fatal("expected error for overlong rule prefix")
	}
}

func TestDeleteRulePerProjectPrefix(t *testing.T) {
	client := &fakeECR{
		rules: []ecrtypes.PullThroughCacheRule{{
			EcrRepositoryPrefix: awssdk.String("lvx-deploy/prj-efuy7c3q/rt"),
		}},
	}
	if err := DeleteRule(context.Background(), client, "lvx-deploy/prj-efuy7c3q/rt"); err != nil {
		t.Fatalf("DeleteRule: %v", err)
	}
	if len(client.rules) != 0 {
		t.Fatalf("expected rule removed, still have %d", len(client.rules))
	}
}
