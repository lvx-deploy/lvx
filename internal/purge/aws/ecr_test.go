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
	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/ecr"
	ecrtypes "github.com/aws/aws-sdk-go-v2/service/ecr/types"
	purgecore "lvx-deploy/internal/purge"
	"testing"
)

type ecrFake struct {
	region, account          string
	repoDeleted, ruleDeleted bool
}

func (f *ecrFake) ListImages(_ context.Context, in *ecr.ListImagesInput, _ ...func(*ecr.Options)) (*ecr.ListImagesOutput, error) {
	if aws.ToString(in.RegistryId) != f.account {
		panic("wrong registry")
	}
	return &ecr.ListImagesOutput{}, nil
}

func (f *ecrFake) BatchDeleteImage(context.Context, *ecr.BatchDeleteImageInput, ...func(*ecr.Options)) (*ecr.BatchDeleteImageOutput, error) {
	return &ecr.BatchDeleteImageOutput{}, nil
}

func (f *ecrFake) DescribeRepositories(_ context.Context, in *ecr.DescribeRepositoriesInput, _ ...func(*ecr.Options)) (*ecr.DescribeRepositoriesOutput, error) {
	name := in.RepositoryNames[0]
	return &ecr.DescribeRepositoriesOutput{Repositories: []ecrtypes.Repository{{RepositoryName: aws.String(name), RegistryId: aws.String(f.account), RepositoryArn: aws.String("arn:aws:ecr:" + f.region + ":" + f.account + ":repository/" + name)}}}, nil
}
func (f *ecrFake) DeleteRepository(_ context.Context, in *ecr.DeleteRepositoryInput, _ ...func(*ecr.Options)) (*ecr.DeleteRepositoryOutput, error) {
	if !in.Force {
		panic("expected force for cache")
	}
	f.repoDeleted = true
	return &ecr.DeleteRepositoryOutput{}, nil
}
func (f *ecrFake) DescribePullThroughCacheRules(_ context.Context, in *ecr.DescribePullThroughCacheRulesInput, _ ...func(*ecr.Options)) (*ecr.DescribePullThroughCacheRulesOutput, error) {
	return &ecr.DescribePullThroughCacheRulesOutput{PullThroughCacheRules: []ecrtypes.PullThroughCacheRule{{EcrRepositoryPrefix: aws.String(in.EcrRepositoryPrefixes[0]), RegistryId: aws.String(f.account)}}}, nil
}
func (f *ecrFake) DeletePullThroughCacheRule(context.Context, *ecr.DeletePullThroughCacheRuleInput, ...func(*ecr.Options)) (*ecr.DeletePullThroughCacheRuleOutput, error) {
	f.ruleDeleted = true
	return &ecr.DeletePullThroughCacheRuleOutput{}, nil
}
func TestDeleteRuntimeRepositoryChecksScope(t *testing.T) {
	scope := purgecore.Scope{AccountID: "123456789012", Region: "us-west-2", ProjectID: "prj-test1234"}
	f := &ecrFake{region: scope.Region, account: scope.AccountID}
	name := "lvx-deploy/prj-test1234/rt/vllm/vllm-openai"
	if err := DeleteRuntimeRepository(context.Background(), f, scope, "lvx-deploy/prj-test12345/rt/image"); err == nil || f.repoDeleted {
		t.Fatal("expected project-prefix rejection")
	}
	f.region = "us-east-1"
	if err := DeleteRuntimeRepository(context.Background(), f, scope, name); err == nil || f.repoDeleted {
		t.Fatal("expected region rejection")
	}
	f.region = scope.Region
	if err := DeleteRuntimeRepository(context.Background(), f, scope, name); err != nil || !f.repoDeleted {
		t.Fatalf("expected deletion: %v", err)
	}
}
func TestDeleteRuntimeRuleRequiresExactPrefixAndAccount(t *testing.T) {
	scope := purgecore.Scope{AccountID: "123456789012", Region: "us-west-2", ProjectID: "prj-test1234"}
	f := &ecrFake{account: "999999999999"}
	prefix := "lvx-deploy/prj-test1234/rt"
	if err := DeleteRuntimeRule(context.Background(), f, scope, prefix); err == nil || f.ruleDeleted {
		t.Fatal("expected account rejection")
	}
	f.account = scope.AccountID
	if err := DeleteRuntimeRule(context.Background(), f, scope, prefix+"/other"); err == nil || f.ruleDeleted {
		t.Fatal("expected prefix rejection")
	}
	if err := DeleteRuntimeRule(context.Background(), f, scope, prefix); err != nil || !f.ruleDeleted {
		t.Fatalf("expected deletion: %v", err)
	}
}
