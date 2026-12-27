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

package service

import (
	"context"
	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/iam"
	iamtypes "github.com/aws/aws-sdk-go-v2/service/iam/types"
	"lvx-deploy/internal/types"
	"reflect"
	"testing"
)

type fakeIAMMutation struct {
	IAMMutationAPI
	role  string
	calls []string
}

func (f *fakeIAMMutation) CreateRole(_ context.Context, in *iam.CreateRoleInput, _ ...func(*iam.Options)) (*iam.CreateRoleOutput, error) {
	f.calls = append(f.calls, "create-role")
	return &iam.CreateRoleOutput{Role: &iamtypes.Role{Arn: aws.String("arn:role")}}, nil
}
func (f *fakeIAMMutation) AttachRolePolicy(context.Context, *iam.AttachRolePolicyInput, ...func(*iam.Options)) (*iam.AttachRolePolicyOutput, error) {
	f.calls = append(f.calls, "attach-managed")
	return &iam.AttachRolePolicyOutput{}, nil
}
func (f *fakeIAMMutation) PutRolePolicy(context.Context, *iam.PutRolePolicyInput, ...func(*iam.Options)) (*iam.PutRolePolicyOutput, error) {
	f.calls = append(f.calls, "put-inline")
	return &iam.PutRolePolicyOutput{}, nil
}
func (f *fakeIAMMutation) CreateInstanceProfile(context.Context, *iam.CreateInstanceProfileInput, ...func(*iam.Options)) (*iam.CreateInstanceProfileOutput, error) {
	f.calls = append(f.calls, "create-profile")
	return &iam.CreateInstanceProfileOutput{}, nil
}
func (f *fakeIAMMutation) AddRoleToInstanceProfile(_ context.Context, in *iam.AddRoleToInstanceProfileInput, _ ...func(*iam.Options)) (*iam.AddRoleToInstanceProfileOutput, error) {
	f.calls = append(f.calls, "add-role")
	f.role = aws.ToString(in.RoleName)
	return &iam.AddRoleToInstanceProfileOutput{}, nil
}
func (f *fakeIAMMutation) GetInstanceProfile(context.Context, *iam.GetInstanceProfileInput, ...func(*iam.Options)) (*iam.GetInstanceProfileOutput, error) {
	f.calls = append(f.calls, "check-profile")
	return &iam.GetInstanceProfileOutput{InstanceProfile: &iamtypes.InstanceProfile{Roles: []iamtypes.Role{{RoleName: aws.String(f.role)}}}}, nil
}
func (f *fakeIAMMutation) RemoveRoleFromInstanceProfile(context.Context, *iam.RemoveRoleFromInstanceProfileInput, ...func(*iam.Options)) (*iam.RemoveRoleFromInstanceProfileOutput, error) {
	f.calls = append(f.calls, "remove-role")
	return &iam.RemoveRoleFromInstanceProfileOutput{}, nil
}
func (f *fakeIAMMutation) DeleteInstanceProfile(context.Context, *iam.DeleteInstanceProfileInput, ...func(*iam.Options)) (*iam.DeleteInstanceProfileOutput, error) {
	f.calls = append(f.calls, "delete-profile")
	return &iam.DeleteInstanceProfileOutput{}, nil
}
func (f *fakeIAMMutation) ListAttachedRolePolicies(context.Context, *iam.ListAttachedRolePoliciesInput, ...func(*iam.Options)) (*iam.ListAttachedRolePoliciesOutput, error) {
	f.calls = append(f.calls, "list-managed")
	return &iam.ListAttachedRolePoliciesOutput{}, nil
}
func (f *fakeIAMMutation) ListRolePolicies(context.Context, *iam.ListRolePoliciesInput, ...func(*iam.Options)) (*iam.ListRolePoliciesOutput, error) {
	f.calls = append(f.calls, "list-inline")
	return &iam.ListRolePoliciesOutput{}, nil
}
func (f *fakeIAMMutation) DeleteRole(context.Context, *iam.DeleteRoleInput, ...func(*iam.Options)) (*iam.DeleteRoleOutput, error) {
	f.calls = append(f.calls, "delete-role")
	return &iam.DeleteRoleOutput{}, nil
}

func TestIAMMutationsUseInjectedClient(t *testing.T) {
	fake := &fakeIAMMutation{}
	audit := &fakeClients{}
	factory := func(string) (Clients, error) {
		return Clients{EC2: audit, ELBV2: audit, IAM: audit, IAMMutation: fake, AutoScaling: audit, Logs: audit, S3: audit}, nil
	}
	d := NewDeployer(fakeProvider{}, types.Service{ID: "srv-test"}, factory)
	d.state.Region = "us-west-2"
	if err := d.createIAMRole(context.Background()); err != nil {
		t.Fatal(err)
	}
	if d.state.IAMRoleARN != "arn:role" || !d.state.AuthPolicyPresent || !d.state.LogsPolicyUsageOK {
		t.Fatalf("state=%+v", d.state)
	}
	want := []string{"create-role", "attach-managed", "put-inline", "put-inline", "create-profile", "add-role", "check-profile"}
	if !reflect.DeepEqual(fake.calls, want) {
		t.Fatalf("create calls=%v", fake.calls)
	}
	fake.calls = nil
	if err := d.deleteIAMRole(context.Background()); err != nil {
		t.Fatal(err)
	}
	want = []string{"remove-role", "delete-profile", "list-managed", "list-inline", "delete-role"}
	if !reflect.DeepEqual(fake.calls, want) {
		t.Fatalf("delete calls=%v", fake.calls)
	}
}
