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

package purge

import (
	"context"
	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/iam"
	types "github.com/aws/aws-sdk-go-v2/service/iam/types"
	"testing"
)

type policyFake struct{}

func (policyFake) ListPolicies(context.Context, *iam.ListPoliciesInput, ...func(*iam.Options)) (*iam.ListPoliciesOutput, error) {
	return &iam.ListPoliciesOutput{Policies: []types.Policy{{PolicyName: aws.String("LvxDeployBoundary-prj-test1234"), Arn: aws.String("arn:policy")}}}, nil
}
func (policyFake) ListPolicyTags(context.Context, *iam.ListPolicyTagsInput, ...func(*iam.Options)) (*iam.ListPolicyTagsOutput, error) {
	panic("bootstrap policies are not tag-scanned")
}
func TestOrphanBootstrapPolicyBlocksPurge(t *testing.T) {
	found, err := policyCandidates(context.Background(), "prj-test1234", policyFake{}, false)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := found["unclassified_iam_policy\tarn:policy"]; !ok {
		t.Fatalf("missing blocker: %v", found)
	}
	found, err = policyCandidates(context.Background(), "prj-test1234", policyFake{}, true)
	if err != nil || len(found) != 0 {
		t.Fatalf("expected stack to own policy: %v %v", found, err)
	}
}
