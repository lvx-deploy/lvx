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
	"errors"
	"strings"
	"testing"

	plantypes "lvx-deploy/internal/types/plan"
	"lvx-deploy/internal/types/state"
)

func TestIsRootCallerARN(t *testing.T) {
	t.Parallel()

	tests := []struct {
		arn  string
		want bool
	}{
		{arn: "arn:aws:iam::123456789012:root", want: true},
		{arn: "arn:aws:sts::123456789012:assumed-role/Admin/session", want: false},
		{arn: "arn:aws:iam::123456789012:user/alice", want: false},
		{arn: "", want: false},
	}

	for _, tc := range tests {
		t.Run(tc.arn, func(t *testing.T) {
			t.Parallel()
			if got := IsRootCallerARN(tc.arn); got != tc.want {
				t.Fatalf("IsRootCallerARN(%q) = %v, want %v", tc.arn, got, tc.want)
			}
		})
	}
}

func TestApplyAWSBinding(t *testing.T) {
	t.Parallel()

	plan := plantypes.Project{
		ID:   "prj-test",
		Name: "demo",
		Provider: plantypes.Provider{
			AWS: &plantypes.ProviderAWS{Region: "us-west-2"},
		},
	}
	identity := AWSIdentity{
		AccountID: "111122223333",
		CallerARN: "arn:aws:sts::111122223333:assumed-role/Admin/session",
	}

	t.Run("new binding creates state shell", func(t *testing.T) {
		t.Parallel()
		got, outcome, changed, err := ApplyAWSBinding(plan, state.Project{}, identity)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if outcome != OutcomeNewlyBound || !changed {
			t.Fatalf("outcome=%q changed=%v, want newly_bound true", outcome, changed)
		}
		if got.ID != plan.ID {
			t.Fatalf("state id = %q, want %q", got.ID, plan.ID)
		}
		if got.Provider.AWS == nil {
			t.Fatal("expected provider.aws in state")
		}
		if got.Provider.AWS.AccountID != identity.AccountID {
			t.Fatalf("account_id = %q, want %q", got.Provider.AWS.AccountID, identity.AccountID)
		}
		if got.Provider.AWS.Region != "us-west-2" {
			t.Fatalf("region = %q, want plan region us-west-2", got.Provider.AWS.Region)
		}
	})

	t.Run("matching existing account is idempotent", func(t *testing.T) {
		t.Parallel()
		existing := state.Project{
			ID: plan.ID,
			Provider: state.ProjectProvider{
				AWS: &state.ProviderAWS{
					Region:    "us-west-2",
					AccountID: identity.AccountID,
				},
			},
		}
		got, outcome, changed, err := ApplyAWSBinding(plan, existing, identity)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if outcome != OutcomeAlreadyBound || changed {
			t.Fatalf("outcome=%q changed=%v, want already_bound false", outcome, changed)
		}
		if got.Provider.AWS.AccountID != identity.AccountID {
			t.Fatalf("account_id changed to %q", got.Provider.AWS.AccountID)
		}
	})

	t.Run("mismatched account hard stops", func(t *testing.T) {
		t.Parallel()
		existing := state.Project{
			ID: plan.ID,
			Provider: state.ProjectProvider{
				AWS: &state.ProviderAWS{
					Region:    "us-west-2",
					AccountID: "999988887777",
				},
			},
		}
		_, _, _, err := ApplyAWSBinding(plan, existing, identity)
		if !errors.Is(err, ErrAccountMismatch) {
			t.Fatalf("expected ErrAccountMismatch, got %v", err)
		}
	})

	t.Run("root credentials rejected", func(t *testing.T) {
		t.Parallel()
		rootIdentity := AWSIdentity{
			AccountID: "111122223333",
			CallerARN: "arn:aws:iam::111122223333:root",
		}
		_, _, _, err := ApplyAWSBinding(plan, state.Project{}, rootIdentity)
		if !errors.Is(err, ErrRootCredentials) {
			t.Fatalf("expected ErrRootCredentials, got %v", err)
		}
	})

	t.Run("plan region remains authoritative", func(t *testing.T) {
		t.Parallel()
		existing := state.Project{
			ID: plan.ID,
			Provider: state.ProjectProvider{
				AWS: &state.ProviderAWS{
					Region:    "us-east-1",
					AccountID: identity.AccountID,
				},
			},
		}
		got, outcome, changed, err := ApplyAWSBinding(plan, existing, identity)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if outcome != OutcomeRegionCorrected || !changed {
			t.Fatalf("outcome=%q changed=%v, want region_corrected true", outcome, changed)
		}
		if got.Provider.AWS.Region != "us-west-2" {
			t.Fatalf("region = %q, want us-west-2 from plan", got.Provider.AWS.Region)
		}
	})

	t.Run("plan and state id mismatch", func(t *testing.T) {
		t.Parallel()
		existing := state.Project{
			ID: "prj-other",
			Provider: state.ProjectProvider{
				AWS: &state.ProviderAWS{Region: "us-west-2"},
			},
		}
		_, _, _, err := ApplyAWSBinding(plan, existing, identity)
		if !errors.Is(err, ErrProjectIDMismatch) {
			t.Fatalf("expected ErrProjectIDMismatch, got %v", err)
		}
	})
}

func TestApplyAWSBinding_PreservesExistingStateFields(t *testing.T) {
	t.Parallel()

	plan := plantypes.Project{
		ID: "prj-test",
		Provider: plantypes.Provider{
			AWS: &plantypes.ProviderAWS{Region: "us-west-2"},
		},
	}
	existing := state.Project{
		ID: plan.ID,
		Provider: state.ProjectProvider{
			AWS: &state.ProviderAWS{
				Region:    "us-west-2",
				AccountID: "111122223333",
				Storage: state.Storage{
					BucketName: "lvx-demo-bucket",
				},
			},
		},
	}
	identity := AWSIdentity{
		AccountID: "111122223333",
		CallerARN: "arn:aws:sts::111122223333:assumed-role/Admin/session",
	}

	got, _, changed, err := ApplyAWSBinding(plan, existing, identity)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if changed {
		t.Fatal("expected no changes for matching rerun")
	}
	if got.Provider.AWS.Storage.BucketName != "lvx-demo-bucket" {
		t.Fatalf("storage bucket lost: %#v", got.Provider.AWS.Storage)
	}
}

func TestApplyAWSBinding_ErrorMessages(t *testing.T) {
	t.Parallel()

	plan := plantypes.Project{
		ID: "prj-test",
		Provider: plantypes.Provider{
			AWS: &plantypes.ProviderAWS{Region: "us-west-2"},
		},
	}
	existing := state.Project{
		ID: plan.ID,
		Provider: state.ProjectProvider{
			AWS: &state.ProviderAWS{AccountID: "999988887777", Region: "us-west-2"},
		},
	}
	identity := AWSIdentity{
		AccountID: "111122223333",
		CallerARN: "arn:aws:sts::111122223333:assumed-role/Admin/session",
	}

	_, _, _, err := ApplyAWSBinding(plan, existing, identity)
	if err == nil || !strings.Contains(err.Error(), "999988887777") || !strings.Contains(err.Error(), "111122223333") {
		t.Fatalf("expected mismatch detail, got %v", err)
	}
}
