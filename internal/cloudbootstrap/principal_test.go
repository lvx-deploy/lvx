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

package cloudbootstrap

import (
	"context"
	"errors"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/iam"
	iamtypes "github.com/aws/aws-sdk-go-v2/service/iam/types"
)

func TestAssumedRoleNameFromCallerARN(t *testing.T) {
	t.Parallel()

	tests := []struct {
		arn  string
		want string
		ok   bool
	}{
		{
			arn:  "arn:aws:sts::111122223333:assumed-role/Admin/session",
			want: "Admin",
			ok:   true,
		},
		{
			arn:  "arn:aws:sts::111122223333:assumed-role/AWSReservedSSO_DevAdmin_abc123/lucas",
			want: "AWSReservedSSO_DevAdmin_abc123",
			ok:   true,
		},
		{arn: "arn:aws:iam::111122223333:role/Admin", ok: false},
		{arn: "arn:aws:sts::111122223333:assumed-role/Admin", ok: false},
	}
	for _, tc := range tests {
		got, ok := assumedRoleNameFromCallerARN(tc.arn)
		if ok != tc.ok || got != tc.want {
			t.Fatalf("assumedRoleNameFromCallerARN(%q) = (%q, %v), want (%q, %v)", tc.arn, got, ok, tc.want, tc.ok)
		}
	}
}

func TestValidateBootstrapPrincipalARN(t *testing.T) {
	t.Parallel()

	validRole := "arn:aws:iam::111122223333:role/aws-reserved/sso.amazonaws.com/AWSReservedSSO_DevAdmin_abc123"
	if err := validateBootstrapPrincipalARN(validRole); err != nil {
		t.Fatalf("valid role: %v", err)
	}
	if err := validateBootstrapPrincipalARN("arn:aws:iam::111122223333:user/alice"); err != nil {
		t.Fatalf("valid user: %v", err)
	}
	if err := validateBootstrapPrincipalARN("arn:aws:sts::111122223333:assumed-role/Admin/session"); !errors.Is(err, ErrInvalidBootstrapPrincipal) {
		t.Fatalf("assumed-role explicit: got %v", err)
	}
	if err := validateBootstrapPrincipalARN("arn:aws:iam::111122223333:root"); !errors.Is(err, ErrRootCredentials) {
		t.Fatalf("root: got %v", err)
	}
}

type fakeIAMGetRole struct {
	arn string
}

func (f fakeIAMGetRole) GetRole(_ context.Context, params *iam.GetRoleInput, _ ...func(*iam.Options)) (*iam.GetRoleOutput, error) {
	name := aws.ToString(params.RoleName)
	if f.arn == "" {
		return nil, &iamtypes.NoSuchEntityException{Message: aws.String("missing")}
	}
	return &iam.GetRoleOutput{
		Role: &iamtypes.Role{
			RoleName: aws.String(name),
			Arn:      aws.String(f.arn),
		},
	}, nil
}

func TestResolveBootstrapPrincipalARN(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	cfg := aws.Config{Region: "us-west-2"}
	ssoRoleARN := "arn:aws:iam::111122223333:role/aws-reserved/sso.amazonaws.com/AWSReservedSSO_DevAdmin_abc123"

	t.Run("explicit role", func(t *testing.T) {
		got, err := ResolveBootstrapPrincipalARN(ctx, cfg, "", ssoRoleARN)
		if err != nil || got != ssoRoleARN {
			t.Fatalf("got %q err %v", got, err)
		}
	})

	t.Run("iam role caller", func(t *testing.T) {
		caller := "arn:aws:iam::111122223333:role/Admin"
		got, err := ResolveBootstrapPrincipalARN(ctx, cfg, caller, "")
		if err != nil || got != caller {
			t.Fatalf("got %q err %v", got, err)
		}
	})

	t.Run("assumed role resolves via GetRole", func(t *testing.T) {
		caller := "arn:aws:sts::111122223333:assumed-role/AWSReservedSSO_DevAdmin_abc123/lucas"
		got, err := normalizeBootstrapPrincipalARN(ctx, fakeIAMGetRole{arn: ssoRoleARN}, caller)
		if err != nil || got != ssoRoleARN {
			t.Fatalf("got %q err %v", got, err)
		}
	})
}
