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
	"lvx-deploy/internal/defaults"
	"lvx-deploy/internal/types/state"
	"testing"

	awssdk "github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/secretsmanager"
	smtypes "github.com/aws/aws-sdk-go-v2/service/secretsmanager/types"
)

type fakeSecretsManager struct {
	createCalled   int
	putCalled      int
	deleteCalled   int
	describeCalled int
	createARN      string
	describeARN    string
	createErr      error
}

func (f *fakeSecretsManager) CreateSecret(
	_ context.Context,
	_ *secretsmanager.CreateSecretInput,
	_ ...func(*secretsmanager.Options),
) (*secretsmanager.CreateSecretOutput, error) {
	f.createCalled++
	return &secretsmanager.CreateSecretOutput{ARN: awssdk.String(f.createARN)}, f.createErr
}

func (f *fakeSecretsManager) PutSecretValue(
	_ context.Context,
	_ *secretsmanager.PutSecretValueInput,
	_ ...func(*secretsmanager.Options),
) (*secretsmanager.PutSecretValueOutput, error) {
	f.putCalled++
	return &secretsmanager.PutSecretValueOutput{}, nil
}

func (f *fakeSecretsManager) DeleteSecret(
	_ context.Context,
	_ *secretsmanager.DeleteSecretInput,
	_ ...func(*secretsmanager.Options),
) (*secretsmanager.DeleteSecretOutput, error) {
	f.deleteCalled++
	return &secretsmanager.DeleteSecretOutput{}, nil
}

func (f *fakeSecretsManager) DescribeSecret(
	_ context.Context,
	_ *secretsmanager.DescribeSecretInput,
	_ ...func(*secretsmanager.Options),
) (*secretsmanager.DescribeSecretOutput, error) {
	f.describeCalled++
	return &secretsmanager.DescribeSecretOutput{ARN: awssdk.String(f.describeARN)}, nil
}

func TestEnsureProjectHuggingFaceSecret_NoExisting(t *testing.T) {
	sm := &fakeSecretsManager{createARN: "arn:aws:secretsmanager:us-east-1:123456789012:secret:" + defaults.ProjectCredentialSecretName("prj-1", defaults.ProjectSecretHuggingFaceSuffix)}

	arn, created, err := ensureProjectHuggingFaceSecret(
		context.Background(),
		sm,
		"prj-1",
		"hf-token-123",
		state.HuggingFaceSecret{},
	)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if sm.createCalled != 1 {
		t.Errorf("expected CreateSecret called once, got %d", sm.createCalled)
	}
	if sm.putCalled != 0 {
		t.Errorf("expected PutSecretValue not called, got %d", sm.putCalled)
	}
	if !created {
		t.Error("expected created=true for new secret")
	}
	if arn != sm.createARN {
		t.Errorf("expected arn=%q, got %q", sm.createARN, arn)
	}
}

func TestEnsureProjectHuggingFaceSecret_Existing(t *testing.T) {
	existingARN := "arn:aws:secretsmanager:us-east-1:123456789012:secret:" + defaults.ProjectCredentialSecretName("prj-2", defaults.ProjectSecretHuggingFaceSuffix)
	sm := &fakeSecretsManager{}

	arn, created, err := ensureProjectHuggingFaceSecret(
		context.Background(),
		sm,
		"prj-2",
		"new-token",
		state.HuggingFaceSecret{
			CredentialsSecretARN: existingARN,
		},
	)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if sm.putCalled != 1 {
		t.Errorf("expected PutSecretValue called once, got %d", sm.putCalled)
	}
	if sm.createCalled != 0 {
		t.Errorf("expected CreateSecret not called, got %d", sm.createCalled)
	}
	if created {
		t.Error("expected created=false for update-only operation")
	}
	if arn != existingARN {
		t.Errorf("expected arn=%q (unchanged), got %q", existingARN, arn)
	}
}

func TestEnsureProjectHuggingFaceSecret_RecoversARNWhenCreateAlreadyExists(t *testing.T) {
	wantARN := "arn:aws:secretsmanager:us-east-1:123456789012:secret:" + defaults.ProjectCredentialSecretName("prj-retry", defaults.ProjectSecretHuggingFaceSuffix) + "-abcdef"
	sm := &fakeSecretsManager{
		createErr:   &smtypes.ResourceExistsException{},
		describeARN: wantARN,
	}

	arn, _, err := ensureProjectHuggingFaceSecret(
		context.Background(), sm, "prj-retry", "new-token", state.HuggingFaceSecret{},
	)
	if err != nil {
		t.Fatalf("recover existing secret: %v", err)
	}
	if arn != wantARN {
		t.Fatalf("arn = %q, want %q", arn, wantARN)
	}
	if sm.putCalled != 1 || sm.describeCalled != 1 {
		t.Fatalf("put/describe calls = %d/%d, want 1/1", sm.putCalled, sm.describeCalled)
	}
}
