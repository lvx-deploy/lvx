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
	iamtypes "github.com/aws/aws-sdk-go-v2/service/iam/types"
	purgecore "lvx-deploy/internal/purge"
	"testing"
)

type iamFake struct {
	profileProject string
	foreignRole    bool
	writes         int
}

const roleName = "lvx-prj-test1234-shared-build"

func (f *iamFake) GetRole(context.Context, *iam.GetRoleInput, ...func(*iam.Options)) (*iam.GetRoleOutput, error) {
	return &iam.GetRoleOutput{Role: &iamtypes.Role{RoleName: aws.String(roleName), Arn: aws.String("arn:aws:iam::123456789012:role/" + roleName)}}, nil
}
func (f *iamFake) ListRoleTags(context.Context, *iam.ListRoleTagsInput, ...func(*iam.Options)) (*iam.ListRoleTagsOutput, error) {
	return &iam.ListRoleTagsOutput{Tags: []iamtypes.Tag{{Key: aws.String("lvx-deploy:managed"), Value: aws.String("true")}, {Key: aws.String("lvx-deploy:project_id"), Value: aws.String("prj-test1234")}}}, nil
}
func (f *iamFake) ListInstanceProfilesForRole(context.Context, *iam.ListInstanceProfilesForRoleInput, ...func(*iam.Options)) (*iam.ListInstanceProfilesForRoleOutput, error) {
	roles := []iamtypes.Role{{RoleName: aws.String(roleName)}}
	if f.foreignRole {
		roles = append(roles, iamtypes.Role{RoleName: aws.String("other")})
	}
	return &iam.ListInstanceProfilesForRoleOutput{InstanceProfiles: []iamtypes.InstanceProfile{{InstanceProfileName: aws.String(roleName), Arn: aws.String("arn:aws:iam::123456789012:instance-profile/" + roleName), Roles: roles}}}, nil
}
func (f *iamFake) ListInstanceProfileTags(context.Context, *iam.ListInstanceProfileTagsInput, ...func(*iam.Options)) (*iam.ListInstanceProfileTagsOutput, error) {
	return &iam.ListInstanceProfileTagsOutput{Tags: []iamtypes.Tag{{Key: aws.String("lvx-deploy:managed"), Value: aws.String("true")}, {Key: aws.String("lvx-deploy:project_id"), Value: aws.String(f.profileProject)}}}, nil
}
func (f *iamFake) ListAttachedRolePolicies(context.Context, *iam.ListAttachedRolePoliciesInput, ...func(*iam.Options)) (*iam.ListAttachedRolePoliciesOutput, error) {
	return &iam.ListAttachedRolePoliciesOutput{}, nil
}
func (f *iamFake) ListRolePolicies(context.Context, *iam.ListRolePoliciesInput, ...func(*iam.Options)) (*iam.ListRolePoliciesOutput, error) {
	return &iam.ListRolePoliciesOutput{}, nil
}
func (f *iamFake) RemoveRoleFromInstanceProfile(context.Context, *iam.RemoveRoleFromInstanceProfileInput, ...func(*iam.Options)) (*iam.RemoveRoleFromInstanceProfileOutput, error) {
	f.writes++
	return &iam.RemoveRoleFromInstanceProfileOutput{}, nil
}
func (f *iamFake) DeleteInstanceProfile(context.Context, *iam.DeleteInstanceProfileInput, ...func(*iam.Options)) (*iam.DeleteInstanceProfileOutput, error) {
	f.writes++
	return &iam.DeleteInstanceProfileOutput{}, nil
}
func (f *iamFake) DetachRolePolicy(context.Context, *iam.DetachRolePolicyInput, ...func(*iam.Options)) (*iam.DetachRolePolicyOutput, error) {
	f.writes++
	return &iam.DetachRolePolicyOutput{}, nil
}
func (f *iamFake) DeleteRolePolicy(context.Context, *iam.DeleteRolePolicyInput, ...func(*iam.Options)) (*iam.DeleteRolePolicyOutput, error) {
	f.writes++
	return &iam.DeleteRolePolicyOutput{}, nil
}
func (f *iamFake) DeleteRole(context.Context, *iam.DeleteRoleInput, ...func(*iam.Options)) (*iam.DeleteRoleOutput, error) {
	f.writes++
	return &iam.DeleteRoleOutput{}, nil
}
func TestDeleteProjectRoleRejectsUnownedProfilesBeforeMutation(t *testing.T) {
	scope := purgecore.Scope{AccountID: "123456789012", Region: "us-west-2", ProjectID: "prj-test1234"}
	for _, f := range []*iamFake{{profileProject: "prj-other123"}, {profileProject: scope.ProjectID, foreignRole: true}} {
		if err := DeleteProjectRole(context.Background(), f, scope, roleName); err == nil || f.writes != 0 {
			t.Fatalf("expected refusal before mutation, err=%v writes=%d", err, f.writes)
		}
	}
	f := &iamFake{profileProject: scope.ProjectID}
	if err := DeleteProjectRole(context.Background(), f, scope, roleName); err != nil || f.writes != 3 {
		t.Fatalf("expected role cleanup, err=%v writes=%d", err, f.writes)
	}
}
