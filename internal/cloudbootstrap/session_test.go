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

	plantypes "lvx-deploy/internal/types/plan"
	"lvx-deploy/internal/types/state"

	"github.com/aws/aws-sdk-go-v2/aws"
)

func TestEnsureBootstrapped(t *testing.T) {
	t.Parallel()

	t.Run("missing account", func(t *testing.T) {
		t.Parallel()
		_, err := EnsureBootstrapped(state.Project{})
		if !errors.Is(err, ErrNotBootstrapped) {
			t.Fatalf("expected ErrNotBootstrapped, got %v", err)
		}
	})

	t.Run("missing deploy role", func(t *testing.T) {
		t.Parallel()
		_, err := EnsureBootstrapped(state.Project{
			Provider: state.ProjectProvider{
				AWS: &state.ProviderAWS{AccountID: "111"},
			},
		})
		if !errors.Is(err, ErrNotBootstrapped) {
			t.Fatalf("expected ErrNotBootstrapped, got %v", err)
		}
	})

	t.Run("ok", func(t *testing.T) {
		t.Parallel()
		got, err := EnsureBootstrapped(state.Project{
			Provider: state.ProjectProvider{
				AWS: &state.ProviderAWS{
					AccountID:         "111",
					AutomationRoleARN: "arn:aws:iam::111:role/LvxDeployAutomationRole-prj-test1234",
				},
			},
		})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if got.AccountID != "111" {
			t.Fatalf("account = %q", got.AccountID)
		}
	})
}

func TestVerifyOperatorAccount(t *testing.T) {
	t.Parallel()

	binding := BootstrapBinding{AccountID: "111122223333"}

	if err := VerifyOperatorAccount(binding, "111122223333"); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	err := VerifyOperatorAccount(binding, "999988887777")
	if !IsAccountMismatch(err) {
		t.Fatalf("expected account mismatch, got %v", err)
	}
}

func TestOpenAWSSessionFromProjects_RegionAuthoritative(t *testing.T) {
	t.Parallel()

	plan := plantypes.Project{
		ID: "prj-test1234",
		Provider: plantypes.Provider{
			AWS: &plantypes.ProviderAWS{Region: "us-west-2"},
		},
	}
	stateProj := state.Project{
		ID: "prj-test1234",
		Provider: state.ProjectProvider{
			AWS: &state.ProviderAWS{
				Region:                    "us-east-1",
				AccountID:                 "111122223333",
				AutomationRoleARN:         "arn:aws:iam::111122223333:role/LvxDeployAutomationRole-prj-test1234",
				OperatorRoleARNs:          []string{"arn:aws:iam::111122223333:role/Admin"},
				SessionRoleARN:            "arn:aws:iam::111122223333:role/LvxDeploySessionRole-prj-test1234",
				SessionInstanceProfileARN: "arn:aws:iam::111122223333:instance-profile/LvxDeploySessionProfile-prj-test1234",
				BootstrapStackName:        "lvx-prj-test1234-bootstrap",
				BootstrapTemplateVersion:  BootstrapTemplateVersion,
			},
		},
	}

	session, err := openAWSSessionFromProjects(context.Background(), plan, stateProj, testSessionDeps("111122223333"))
	if err != nil {
		t.Fatalf("openAWSSessionFromProjects: %v", err)
	}
	if session.Region != "us-west-2" {
		t.Fatalf("region = %q, want us-west-2 from plan", session.Region)
	}
	if session.Config.Region != "us-west-2" {
		t.Fatalf("config region = %q, want us-west-2", session.Config.Region)
	}
}

func TestOpenAWSSessionFromProjects_RootCredentialsRejected(t *testing.T) {
	t.Parallel()

	plan := plantypes.Project{
		ID: "prj-test1234",
		Provider: plantypes.Provider{
			AWS: &plantypes.ProviderAWS{Region: "us-west-2"},
		},
	}
	stateProj := state.Project{
		ID: "prj-test1234",
		Provider: state.ProjectProvider{
			AWS: &state.ProviderAWS{
				AccountID:         "111122223333",
				AutomationRoleARN: "arn:aws:iam::111122223333:role/LvxDeployAutomationRole-prj-test1234",
			},
		},
	}

	deps := testSessionDeps("111122223333")
	deps.operatorIdentity = func(_ context.Context, _ aws.Config) (AWSIdentity, error) {
		return AWSIdentity{
			AccountID: "111122223333",
			CallerARN: "arn:aws:iam::111122223333:root",
		}, nil
	}

	_, err := openAWSSessionFromProjects(context.Background(), plan, stateProj, deps)
	if !errors.Is(err, ErrRootCredentials) {
		t.Fatalf("expected ErrRootCredentials, got %v", err)
	}
}

func TestOpenAWSSessionFromProjects_AccountMismatch(t *testing.T) {
	t.Parallel()

	plan := plantypes.Project{
		ID: "prj-test1234",
		Provider: plantypes.Provider{
			AWS: &plantypes.ProviderAWS{Region: "us-west-2"},
		},
	}
	stateProj := state.Project{
		ID: "prj-test1234",
		Provider: state.ProjectProvider{
			AWS: &state.ProviderAWS{
				AccountID:         "111122223333",
				AutomationRoleARN: "arn:aws:iam::111122223333:role/LvxDeployAutomationRole-prj-test1234",
			},
		},
	}

	_, err := openAWSSessionFromProjects(context.Background(), plan, stateProj, testSessionDeps("999988887777"))
	if !IsAccountMismatch(err) {
		t.Fatalf("expected account mismatch, got %v", err)
	}
}

func TestOpenAWSSessionFromProjects_NotBootstrapped(t *testing.T) {
	t.Parallel()

	plan := plantypes.Project{
		ID: "prj-test1234",
		Provider: plantypes.Provider{
			AWS: &plantypes.ProviderAWS{Region: "us-west-2"},
		},
	}

	_, err := openAWSSessionFromProjects(context.Background(), plan, state.Project{ID: "prj-test1234"}, testSessionDeps("111122223333"))
	if !errors.Is(err, ErrNotBootstrapped) {
		t.Fatalf("expected ErrNotBootstrapped, got %v", err)
	}
}

func TestOpenAWSSessionFromProjects_DeployRoleAccountMismatch(t *testing.T) {
	t.Parallel()

	plan := plantypes.Project{
		ID: "prj-test1234",
		Provider: plantypes.Provider{
			AWS: &plantypes.ProviderAWS{Region: "us-west-2"},
		},
	}
	stateProj := state.Project{
		ID: "prj-test1234",
		Provider: state.ProjectProvider{
			AWS: &state.ProviderAWS{
				AccountID:         "111122223333",
				AutomationRoleARN: "arn:aws:iam::111122223333:role/LvxDeployAutomationRole-prj-test1234",
			},
		},
	}

	deps := testSessionDeps("111122223333")
	deps.deployIdentity = func(_ context.Context, _ aws.Config) (AWSIdentity, error) {
		return AWSIdentity{
			AccountID: "999988887777",
			CallerARN: "arn:aws:sts::999988887777:assumed-role/LvxDeployAutomationRole-prj-test1234/lvx-deploy",
		}, nil
	}

	_, err := openAWSSessionFromProjects(context.Background(), plan, stateProj, deps)
	if !errors.Is(err, ErrAutomationRoleAssume) {
		t.Fatalf("expected ErrAutomationRoleAssume, got %v", err)
	}
}

func testSessionDeps(operatorAccount string) sessionDeps {
	return sessionDeps{
		loadConfig: func(_ context.Context, _, region string) (aws.Config, error) {
			return aws.Config{Region: region}, nil
		},
		retrieveCreds: func(context.Context, aws.Config) (string, error) {
			return "SharedConfigCredentials", nil
		},
		operatorIdentity: func(_ context.Context, _ aws.Config) (AWSIdentity, error) {
			return AWSIdentity{
				AccountID: operatorAccount,
				CallerARN: "arn:aws:sts::" + operatorAccount + ":assumed-role/Admin/session",
			}, nil
		},
		resolvePrincipal: func(_ context.Context, _ aws.Config, identity AWSIdentity) (string, error) {
			return "arn:aws:iam::" + operatorAccount + ":role/Admin", nil
		},
		assumeAutomation: func(_ context.Context, cfg aws.Config, _, _ string) (aws.Config, error) {
			return cfg, nil
		},
		deployIdentity: func(_ context.Context, _ aws.Config) (AWSIdentity, error) {
			return AWSIdentity{
				AccountID: "111122223333",
				CallerARN: "arn:aws:sts::111122223333:assumed-role/LvxDeployAutomationRole-prj-test1234/lvx-deploy",
			}, nil
		},
	}
}

func TestBootstrapTemplateIsCurrent(t *testing.T) {
	t.Parallel()

	if BootstrapTemplateIsCurrent(BootstrapBinding{TemplateVersion: BootstrapTemplateVersion}) {
		// ok
	} else {
		t.Fatal("expected current template")
	}
	if BootstrapTemplateIsCurrent(BootstrapBinding{TemplateVersion: "0"}) {
		t.Fatal("expected outdated template")
	}
}
