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

package preflight

import (
	"context"
	"errors"
	"testing"

	awssdk "github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/ecr"
	ecrtypes "github.com/aws/aws-sdk-go-v2/service/ecr/types"
)

type fakeECRPullThrough struct {
	rules       []ecrtypes.PullThroughCacheRule
	describeErr error
}

func (f *fakeECRPullThrough) DescribePullThroughCacheRules(_ context.Context, params *ecr.DescribePullThroughCacheRulesInput, _ ...func(*ecr.Options)) (*ecr.DescribePullThroughCacheRulesOutput, error) {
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

func TestCheckProjectAccount(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		expected string
		actual   string
		want     string
	}{
		{name: "fail when not bootstrapped", expected: "", actual: "123", want: "FAIL"},
		{name: "ok when match", expected: "123", actual: "123", want: "OK"},
		{name: "fail when mismatch", expected: "123", actual: "456", want: "FAIL"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got := checkProjectAccount(tc.expected, tc.actual)
			if got.Status != tc.want {
				t.Fatalf("status = %q, want %q", got.Status, tc.want)
			}
		})
	}
}

func TestCheckECRPullThroughCacheDetectsStaleCredentialARN(t *testing.T) {
	t.Parallel()
	projectID := "prj-test1234"
	rulePrefix := "lvx-deploy/" + projectID + "/rt"
	client := &fakeECRPullThrough{
		rules: []ecrtypes.PullThroughCacheRule{{
			EcrRepositoryPrefix: awssdk.String(rulePrefix),
			CredentialArn:       awssdk.String("arn:secret:stale"),
		}},
	}
	smVerify := func(context.Context, string) error { return nil }
	got := checkECRPullThroughCache(context.Background(), client, smVerify, projectID, "arn:secret:current", true)
	if got.Status != "FAIL" {
		t.Fatalf("status = %q, want FAIL", got.Status)
	}
}

func TestCheckECRPullThroughCacheOKWhenRuleNotFound(t *testing.T) {
	t.Parallel()
	client := &fakeECRPullThrough{
		describeErr: &ecrtypes.PullThroughCacheRuleNotFoundException{},
	}
	smVerify := func(context.Context, string) error { return nil }
	got := checkECRPullThroughCache(context.Background(), client, smVerify, "prj-test1234", "", true)
	if got.Status != "OK" || got.Detail != "rule will be created on deploy" {
		t.Fatalf("result = %+v, want pending-create OK", got)
	}
}

func TestCheckECRPullThroughCacheDetectsMissingRuleCredential(t *testing.T) {
	t.Parallel()
	projectID := "prj-test1234"
	rulePrefix := "lvx-deploy/" + projectID + "/rt"
	client := &fakeECRPullThrough{
		rules: []ecrtypes.PullThroughCacheRule{{
			EcrRepositoryPrefix: awssdk.String(rulePrefix),
			CredentialArn:       awssdk.String("arn:secret:stale"),
		}},
	}
	smVerify := func(context.Context, string) error { return errors.New("not found") }
	got := checkECRPullThroughCache(context.Background(), client, smVerify, projectID, "arn:secret:stale", true)
	if got.Status != "FAIL" {
		t.Fatalf("status = %q, want FAIL", got.Status)
	}
}

func TestCheckECRPullThroughCacheOKWhenAligned(t *testing.T) {
	t.Parallel()
	projectID := "prj-test1234"
	rulePrefix := "lvx-deploy/" + projectID + "/rt"
	arn := "arn:secret:current"
	client := &fakeECRPullThrough{
		rules: []ecrtypes.PullThroughCacheRule{{
			EcrRepositoryPrefix: awssdk.String(rulePrefix),
			CredentialArn:       awssdk.String(arn),
		}},
	}
	smVerify := func(context.Context, string) error { return nil }
	got := checkECRPullThroughCache(context.Background(), client, smVerify, projectID, arn, true)
	if got.Status != "OK" {
		t.Fatalf("status = %q, want OK", got.Status)
	}
}
