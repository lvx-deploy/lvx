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
	"github.com/aws/aws-sdk-go-v2/service/iam"
	types "github.com/aws/aws-sdk-go-v2/service/iam/types"
	purgecore "lvx-deploy/internal/purge"
	"testing"
)

type profileFake struct{ attached, deleted bool }

func (f *profileFake) GetInstanceProfile(context.Context, *iam.GetInstanceProfileInput, ...func(*iam.Options)) (*iam.GetInstanceProfileOutput, error) {
	p := &types.InstanceProfile{InstanceProfileName: aws.String(roleName), Arn: aws.String("arn:aws:iam::123456789012:instance-profile/" + roleName)}
	if f.attached {
		p.Roles = []types.Role{{RoleName: aws.String("other")}}
	}
	return &iam.GetInstanceProfileOutput{InstanceProfile: p}, nil
}
func (f *profileFake) ListInstanceProfileTags(context.Context, *iam.ListInstanceProfileTagsInput, ...func(*iam.Options)) (*iam.ListInstanceProfileTagsOutput, error) {
	return &iam.ListInstanceProfileTagsOutput{Tags: []types.Tag{{Key: aws.String("lvx-deploy:managed"), Value: aws.String("true")}, {Key: aws.String("lvx-deploy:project_id"), Value: aws.String("prj-test1234")}}}, nil
}
func (f *profileFake) DeleteInstanceProfile(context.Context, *iam.DeleteInstanceProfileInput, ...func(*iam.Options)) (*iam.DeleteInstanceProfileOutput, error) {
	f.deleted = true
	return &iam.DeleteInstanceProfileOutput{}, nil
}
func TestDeleteEmptyProfileRefusesAttachedRole(t *testing.T) {
	scope := purgecore.Scope{AccountID: "123456789012", Region: "us-west-2", ProjectID: "prj-test1234"}
	f := &profileFake{attached: true}
	if err := DeleteEmptyProjectProfile(context.Background(), f, scope, roleName); err == nil || f.deleted {
		t.Fatal("expected attached profile refusal")
	}
	f.attached = false
	if err := DeleteEmptyProjectProfile(context.Background(), f, scope, roleName); err != nil || !f.deleted {
		t.Fatalf("expected deletion: %v", err)
	}
}
