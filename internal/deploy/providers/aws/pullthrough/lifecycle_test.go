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

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/ecr"
	ecrtypes "github.com/aws/aws-sdk-go-v2/service/ecr/types"
	"lvx-deploy/internal/runtimecache"
)

type templateReaderFake struct {
	pages []*ecr.DescribeRepositoryCreationTemplatesOutput
	calls int
}

func (f *templateReaderFake) DescribeRepositoryCreationTemplates(context.Context, *ecr.DescribeRepositoryCreationTemplatesInput, ...func(*ecr.Options)) (*ecr.DescribeRepositoryCreationTemplatesOutput, error) {
	page := f.pages[f.calls]
	f.calls++
	return page, nil
}
func TestInspectTemplate(t *testing.T) {
	prefix := "lvx-deploy/prj-test1234/rt"
	managed := ecrtypes.RepositoryCreationTemplate{Prefix: aws.String(prefix), Description: aws.String("LVX Deploy runtime cache for prj-test1234"), AppliedFor: []ecrtypes.RCTAppliedFor{ecrtypes.RCTAppliedForPullThroughCache}, LifecyclePolicy: aws.String(runtimecache.LifecyclePolicy())}
	for _, tt := range []struct {
		name                 string
		templates            []ecrtypes.RepositoryCreationTemplate
		account              string
		wantError, wantExact bool
	}{
		{"missing", nil, "123456789012", false, false},
		{"matching", []ecrtypes.RepositoryCreationTemplate{managed}, "123456789012", false, true},
		{"ancestor", []ecrtypes.RepositoryCreationTemplate{{Prefix: aws.String("lvx-deploy"), AppliedFor: []ecrtypes.RCTAppliedFor{ecrtypes.RCTAppliedForPullThroughCache}}}, "123456789012", true, false},
		{"sibling", []ecrtypes.RepositoryCreationTemplate{{Prefix: aws.String(prefix + "-other"), AppliedFor: []ecrtypes.RCTAppliedFor{ecrtypes.RCTAppliedForPullThroughCache}}}, "123456789012", false, false},
		{"wrong account", nil, "123456789013", true, false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			f := &templateReaderFake{pages: []*ecr.DescribeRepositoryCreationTemplatesOutput{{RegistryId: aws.String("123456789012"), RepositoryCreationTemplates: tt.templates}}}
			got, err := InspectTemplate(context.Background(), f, tt.account, prefix, "prj-test1234")
			if (err != nil) != tt.wantError || (got != nil) != tt.wantExact {
				t.Fatalf("template=%v err=%v", got, err)
			}
		})
	}
}

type lifecycleReaderFake struct {
	repositories []ecrtypes.Repository
	policies     map[string]string
}

func (f *lifecycleReaderFake) DescribeRepositories(context.Context, *ecr.DescribeRepositoriesInput, ...func(*ecr.Options)) (*ecr.DescribeRepositoriesOutput, error) {
	return &ecr.DescribeRepositoriesOutput{Repositories: f.repositories}, nil
}
func (f *lifecycleReaderFake) GetLifecyclePolicy(_ context.Context, in *ecr.GetLifecyclePolicyInput, _ ...func(*ecr.Options)) (*ecr.GetLifecyclePolicyOutput, error) {
	name := aws.ToString(in.RepositoryName)
	policy, ok := f.policies[name]
	if !ok {
		return nil, &ecrtypes.LifecyclePolicyNotFoundException{}
	}
	return &ecr.GetLifecyclePolicyOutput{RegistryId: in.RegistryId, RepositoryName: in.RepositoryName, LifecyclePolicyText: aws.String(policy)}, nil
}
func TestInspectRepositories(t *testing.T) {
	const account = "123456789012"
	const project = "prj-test1234"
	const name = "lvx-deploy/prj-test1234/rt/vllm/image"
	repo := ecrtypes.Repository{RegistryId: aws.String(account), RepositoryName: aws.String(name), RepositoryArn: aws.String("arn:aws:ecr:us-east-1:" + account + ":repository/" + name)}
	for _, tt := range []struct {
		name    string
		repo    ecrtypes.Repository
		policy  string
		missing int
		fail    bool
	}{
		{"missing", repo, "", 1, false},
		{"matching", repo, runtimecache.LifecyclePolicy(), 0, false},
		{"conflicting", repo, `{"rules":[]}`, 0, true},
		{"foreign", ecrtypes.Repository{RegistryId: aws.String("123456789013"), RepositoryName: aws.String(name)}, "", 0, true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			f := &lifecycleReaderFake{repositories: []ecrtypes.Repository{tt.repo}, policies: map[string]string{}}
			if tt.policy != "" {
				f.policies[name] = tt.policy
			}
			got, err := InspectRepositories(context.Background(), f, account, "us-east-1", project)
			if (err != nil) != tt.fail || (!tt.fail && len(got) != tt.missing) {
				t.Fatalf("missing=%v error=%v", got, err)
			}
		})
	}
}

type cacheLifecycleFake struct {
	fakeECR
	lifecycleReaderFake
	template      *ecrtypes.RepositoryCreationTemplate
	puts, deletes int
	putErr        error
}

const cacheAccount = "123456789012"
const cacheProject = "prj-test1234"
const cachePrefix = "lvx-deploy/" + cacheProject + "/rt"
const cacheRepo = cachePrefix + "/library/busybox"

func (f *cacheLifecycleFake) DescribeRepositoryCreationTemplates(context.Context, *ecr.DescribeRepositoryCreationTemplatesInput, ...func(*ecr.Options)) (*ecr.DescribeRepositoryCreationTemplatesOutput, error) {
	out := &ecr.DescribeRepositoryCreationTemplatesOutput{RegistryId: aws.String(cacheAccount)}
	if f.template != nil {
		out.RepositoryCreationTemplates = []ecrtypes.RepositoryCreationTemplate{*f.template}
	}
	return out, nil
}

func (f *cacheLifecycleFake) DeleteRepositoryCreationTemplate(_ context.Context, in *ecr.DeleteRepositoryCreationTemplateInput, _ ...func(*ecr.Options)) (*ecr.DeleteRepositoryCreationTemplateOutput, error) {
	f.deletes++
	if f.template == nil || aws.ToString(in.Prefix) != aws.ToString(f.template.Prefix) {
		return nil, &ecrtypes.TemplateNotFoundException{}
	}
	f.template = nil
	return &ecr.DeleteRepositoryCreationTemplateOutput{}, nil
}

func (f *cacheLifecycleFake) PutLifecyclePolicy(_ context.Context, in *ecr.PutLifecyclePolicyInput, _ ...func(*ecr.Options)) (*ecr.PutLifecyclePolicyOutput, error) {
	f.puts++
	if f.template == nil || len(f.rules) == 0 {
		return nil, errors.New("cache rule and template must precede adoption")
	}
	if f.putErr != nil {
		return nil, f.putErr
	}
	f.policies[aws.ToString(in.RepositoryName)] = aws.ToString(in.LifecyclePolicyText)
	return &ecr.PutLifecyclePolicyOutput{}, nil
}

func newCacheLifecycleFake() *cacheLifecycleFake {
	return &cacheLifecycleFake{template: &ecrtypes.RepositoryCreationTemplate{
		Prefix: aws.String(cachePrefix), Description: aws.String(templateDescription(cacheProject)),
		AppliedFor:      []ecrtypes.RCTAppliedFor{ecrtypes.RCTAppliedForPullThroughCache},
		LifecyclePolicy: aws.String(runtimecache.LifecyclePolicy()),
	}, lifecycleReaderFake: lifecycleReaderFake{
		repositories: []ecrtypes.Repository{{RegistryId: aws.String(cacheAccount), RepositoryName: aws.String(cacheRepo),
			RepositoryArn: aws.String("arn:aws:ecr:us-east-1:" + cacheAccount + ":repository/" + cacheRepo)}},
		policies: map[string]string{},
	}}
}

func TestEnsureRuntimeCacheRetriesPartialAdoptionAndSkipsMatchingWrites(t *testing.T) {
	ctx := context.Background()
	client := newCacheLifecycleFake()
	rule := RuleConfig{Prefix: cachePrefix, UpstreamURL: "registry-1.docker.io", CredentialsARN: "arn:secret"}
	client.putErr = errors.New("temporary write denial")
	if err := EnsureRuntimeCache(ctx, client, cacheAccount, "us-east-1", cacheProject, rule); !errors.Is(err, client.putErr) {
		t.Fatalf("error = %v", err)
	}
	client.putErr = nil
	for range 2 {
		if err := EnsureRuntimeCache(ctx, client, cacheAccount, "us-east-1", cacheProject, rule); err != nil {
			t.Fatal(err)
		}
	}
	if len(client.created) != 1 || client.puts != 2 {
		t.Fatalf("unexpected writes: rule=%d policy=%d", len(client.created), client.puts)
	}
	rule.RefreshCredentials = true
	if err := EnsureRuntimeCache(ctx, client, cacheAccount, "us-east-1", cacheProject, rule); err != nil {
		t.Fatal(err)
	}
	if len(client.updated) != 1 || client.puts != 2 {
		t.Fatal("refresh must update only the pull-through rule")
	}
}

func TestEnsureRuntimeCachePreservesForeignPolicy(t *testing.T) {
	ctx := context.Background()
	client := newCacheLifecycleFake()
	client.policies[cacheRepo] = `{"rules":[]}`
	rule := RuleConfig{Prefix: cachePrefix, UpstreamURL: "registry-1.docker.io"}
	if err := EnsureRuntimeCache(ctx, client, cacheAccount, "us-east-1", cacheProject, rule); err == nil {
		t.Fatal("expected policy conflict")
	}
	if len(client.created) != 0 || client.puts != 0 {
		t.Fatal("conflict reached mutation")
	}
}

func TestDeleteOwnedTemplateWithoutCacheRule(t *testing.T) {
	ctx := context.Background()
	client := newCacheLifecycleFake()
	client.template = &ecrtypes.RepositoryCreationTemplate{Prefix: aws.String(cachePrefix), Description: aws.String("customer template"), AppliedFor: []ecrtypes.RCTAppliedFor{ecrtypes.RCTAppliedForPullThroughCache}}
	if err := DeleteOwnedTemplate(ctx, client, cacheAccount, cacheProject); err == nil || client.deletes != 0 {
		t.Fatal("foreign template reached deletion")
	}
	client.template.Description = aws.String(templateDescription(cacheProject))
	for range 2 {
		if err := DeleteOwnedTemplate(ctx, client, cacheAccount, cacheProject); err != nil {
			t.Fatal(err)
		}
	}
	if client.deletes != 1 {
		t.Fatalf("delete calls = %d", client.deletes)
	}
}
