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
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"lvx-deploy/internal/defaults"
	"lvx-deploy/internal/repository"
	"lvx-deploy/internal/types/common"
	plantypes "lvx-deploy/internal/types/plan"
	"lvx-deploy/internal/types/state"
	"lvx-deploy/internal/version"
)

const testProjectID = "prj-test1234"

func writeTestPlan(t *testing.T, repo repository.Repository, plan plantypes.Project) {
	t.Helper()
	if plan.Network.Edge.WAF.RateLimitPerFiveMin == 0 {
		plan.Network.Edge.WAF.RateLimitPerFiveMin = defaults.DefaultEdgeWAFRateLimitPerFiveMin
	}
	if err := repo.WritePlan(plan); err != nil {
		t.Fatalf("WritePlan: %v", err)
	}
}

func testIdentityResolver() IdentityResolver {
	return func(_ context.Context, _, _ string) (AWSIdentity, string, error) {
		return AWSIdentity{
			AccountID: "111122223333",
			CallerARN: "arn:aws:sts::111122223333:assumed-role/Admin/session",
		}, "SharedConfigCredentials", nil
	}
}

func newTestRunner(repo repository.Repository, resolve IdentityResolver) *Runner {
	if resolve == nil {
		resolve = testIdentityResolver()
	}
	return &Runner{
		Repo:            repo,
		ResolveIdentity: resolve,
		ResolvePrincipal: func(_ context.Context, _, _ string, _ AWSIdentity, explicit []string) ([]string, error) {
			if roles := NormalizeOperatorRoleARNs(explicit); len(roles) > 0 {
				return roles, nil
			}
			return []string{"arn:aws:iam::111122223333:role/Admin"}, nil
		},
		DeployStack:  testStackDeployer(testStackOutputs(testProjectID)),
		VerifyAssume: testAssumeVerifier(testProjectID),
	}
}

func TestRunner_SuccessfulBootstrap(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	repo := repository.NewWithPaths(
		filepath.Join(dir, "lvx-plan.yaml"),
		filepath.Join(dir, "lvx-state.yaml"),
	)

	plan := plantypes.Project{
		ID:   testProjectID,
		Name: "bootstrap-demo",
		Provider: plantypes.Provider{
			AWS: &plantypes.ProviderAWS{Region: "us-west-2", Profile: "dev"},
		},
		Meta: common.ProjectMeta{
			CreatedAt: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC),
			CLIVer:    version.CurrentCLIVer,
		},
	}
	writeTestPlan(t, repo, plan)

	runner := newTestRunner(repo, func(_ context.Context, profile, region string) (AWSIdentity, string, error) {
		if profile != "dev" {
			t.Fatalf("profile = %q, want dev", profile)
		}
		if region != "us-west-2" {
			t.Fatalf("region = %q, want us-west-2", region)
		}
		return testIdentityResolver()(context.Background(), profile, region)
	})

	result, err := runner.Run(context.Background())
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if result.Outcome != OutcomeNewlyBound {
		t.Fatalf("outcome = %q, want newly_bound", result.Outcome)
	}
	if result.AutomationRoleARN == "" || result.SessionRoleARN == "" {
		t.Fatalf("missing role ARNs: %#v", result)
	}
	if result.AutomationRoleAssumedARN == "" {
		t.Fatal("expected deploy role assumption to be verified")
	}

	gotState, err := repo.ReadState()
	if err != nil {
		t.Fatalf("ReadState: %v", err)
	}
	awsState := gotState.Provider.AWS
	if awsState == nil || awsState.AccountID != "111122223333" {
		t.Fatalf("state not bound: %#v", awsState)
	}
	if awsState.AutomationRoleARN == "" || awsState.SessionRoleARN == "" {
		t.Fatalf("bootstrap metadata not persisted: %#v", awsState)
	}
	if !OperatorRoleARNsEqual(awsState.OperatorRoleARNs, []string{"arn:aws:iam::111122223333:role/Admin"}) {
		t.Fatalf("operator roles = %v", awsState.OperatorRoleARNs)
	}
}

func TestRunner_RepeatedBootstrap(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	repo := repository.NewWithPaths(
		filepath.Join(dir, "lvx-plan.yaml"),
		filepath.Join(dir, "lvx-state.yaml"),
	)

	plan := plantypes.Project{
		ID:   testProjectID,
		Name: "bootstrap-demo",
		Provider: plantypes.Provider{
			AWS: &plantypes.ProviderAWS{Region: "us-west-2"},
		},
	}
	writeTestPlan(t, repo, plan)

	runner := newTestRunner(repo, nil)

	if _, err := runner.Run(context.Background()); err != nil {
		t.Fatalf("first Run: %v", err)
	}
	result, err := runner.Run(context.Background())
	if err != nil {
		t.Fatalf("second Run: %v", err)
	}
	if result.Outcome != OutcomeAlreadyBound {
		t.Fatalf("outcome = %q, want already_bound", result.Outcome)
	}
}

func TestRunner_MissingCredentials(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	repo := repository.NewWithPaths(
		filepath.Join(dir, "lvx-plan.yaml"),
		filepath.Join(dir, "lvx-state.yaml"),
	)
	plan := plantypes.Project{
		ID: testProjectID,
		Provider: plantypes.Provider{
			AWS: &plantypes.ProviderAWS{Region: "us-west-2"},
		},
	}
	writeTestPlan(t, repo, plan)

	runner := newTestRunner(repo, func(context.Context, string, string) (AWSIdentity, string, error) {
		return AWSIdentity{}, "", fmt.Errorf("no AWS credentials resolved: %w", errors.New("ExpiredToken"))
	})

	_, err := runner.Run(context.Background())
	if err == nil {
		t.Fatal("expected credential error")
	}
	if !strings.Contains(err.Error(), "no AWS credentials resolved") ||
		!strings.Contains(err.Error(), "ExpiredToken") {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestRunner_RootCredentialRejection(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	repo := repository.NewWithPaths(
		filepath.Join(dir, "lvx-plan.yaml"),
		filepath.Join(dir, "lvx-state.yaml"),
	)
	plan := plantypes.Project{
		ID: testProjectID,
		Provider: plantypes.Provider{
			AWS: &plantypes.ProviderAWS{Region: "us-west-2"},
		},
	}
	writeTestPlan(t, repo, plan)

	runner := newTestRunner(repo, func(context.Context, string, string) (AWSIdentity, string, error) {
		return AWSIdentity{
			AccountID: "111122223333",
			CallerARN: "arn:aws:iam::111122223333:root",
		}, "SharedConfigCredentials", nil
	})

	_, err := runner.Run(context.Background())
	if !errors.Is(err, ErrRootCredentials) {
		t.Fatalf("expected ErrRootCredentials, got %v", err)
	}
}

func TestRunner_MismatchedExistingAccount(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	repo := repository.NewWithPaths(
		filepath.Join(dir, "lvx-plan.yaml"),
		filepath.Join(dir, "lvx-state.yaml"),
	)
	plan := plantypes.Project{
		ID: testProjectID,
		Provider: plantypes.Provider{
			AWS: &plantypes.ProviderAWS{Region: "us-west-2"},
		},
	}
	writeTestPlan(t, repo, plan)
	if err := repo.WriteState(state.Project{
		ID: plan.ID,
		Provider: state.ProjectProvider{
			AWS: &state.ProviderAWS{
				Region:    "us-west-2",
				AccountID: "999988887777",
			},
		},
	}); err != nil {
		t.Fatalf("WriteState: %v", err)
	}

	runner := newTestRunner(repo, nil)

	_, err := runner.Run(context.Background())
	if !errors.Is(err, ErrAccountMismatch) {
		t.Fatalf("expected ErrAccountMismatch, got %v", err)
	}
}

func TestRunner_MatchingExistingAccount(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	repo := repository.NewWithPaths(
		filepath.Join(dir, "lvx-plan.yaml"),
		filepath.Join(dir, "lvx-state.yaml"),
	)
	plan := plantypes.Project{
		ID: testProjectID,
		Provider: plantypes.Provider{
			AWS: &plantypes.ProviderAWS{Region: "us-west-2"},
		},
	}
	writeTestPlan(t, repo, plan)
	if err := repo.WriteState(state.Project{
		ID: plan.ID,
		Provider: state.ProjectProvider{
			AWS: &state.ProviderAWS{
				Region:    "us-west-2",
				AccountID: "111122223333",
			},
		},
	}); err != nil {
		t.Fatalf("WriteState: %v", err)
	}

	runner := newTestRunner(repo, nil)

	result, err := runner.Run(context.Background())
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if result.Outcome != OutcomeAlreadyBound {
		t.Fatalf("outcome = %q, want already_bound", result.Outcome)
	}
}

func TestRunner_BootstrapPrivilegesFailure(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	repo := repository.NewWithPaths(
		filepath.Join(dir, "lvx-plan.yaml"),
		filepath.Join(dir, "lvx-state.yaml"),
	)
	plan := plantypes.Project{
		ID: testProjectID,
		Provider: plantypes.Provider{
			AWS: &plantypes.ProviderAWS{Region: "us-west-2"},
		},
	}
	writeTestPlan(t, repo, plan)

	runner := newTestRunner(repo, nil)
	runner.DeployStack = stackDeployerFunc(func(context.Context, StackDeployRequest) (StackOutputs, error) {
		return StackOutputs{}, fmt.Errorf("%w: cloudformation:CreateStack denied", ErrBootstrapPrivileges)
	})

	_, err := runner.Run(context.Background())
	if !errors.Is(err, ErrBootstrapPrivileges) {
		t.Fatalf("expected ErrBootstrapPrivileges, got %v", err)
	}
}

func TestRunner_BootstrapPrincipalUsesResolvedRole(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	repo := repository.NewWithPaths(
		filepath.Join(dir, "lvx-plan.yaml"),
		filepath.Join(dir, "lvx-state.yaml"),
	)
	plan := plantypes.Project{
		ID: testProjectID,
		Provider: plantypes.Provider{
			AWS: &plantypes.ProviderAWS{Region: "us-west-2"},
		},
	}
	writeTestPlan(t, repo, plan)

	var gotRoles []string
	runner := newTestRunner(repo, nil)
	runner.DeployStack = stackDeployerFunc(func(_ context.Context, req StackDeployRequest) (StackOutputs, error) {
		gotRoles = append([]string(nil), req.OperatorRoleARNs...)
		return testStackOutputs(testProjectID), nil
	})

	if _, err := runner.Run(context.Background()); err != nil {
		t.Fatalf("Run: %v", err)
	}
	want := []string{"arn:aws:iam::111122223333:role/Admin"}
	if !OperatorRoleARNsEqual(gotRoles, want) {
		t.Fatalf("OperatorRoleARNs = %v, want %v", gotRoles, want)
	}
}

func TestRunner_OperatorRoleFromPlan(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	repo := repository.NewWithPaths(
		filepath.Join(dir, "lvx-plan.yaml"),
		filepath.Join(dir, "lvx-state.yaml"),
	)
	sharedRole := "arn:aws:iam::111122223333:role/aws-reserved/sso.amazonaws.com/AWSReservedSSO_Team"
	plan := plantypes.Project{
		ID: testProjectID,
		Provider: plantypes.Provider{
			AWS: &plantypes.ProviderAWS{
				Region:        "us-west-2",
				OperatorRoles: []string{sharedRole},
			},
		},
	}
	writeTestPlan(t, repo, plan)

	var gotRoles []string
	runner := newTestRunner(repo, nil)
	runner.DeployStack = stackDeployerFunc(func(_ context.Context, req StackDeployRequest) (StackOutputs, error) {
		gotRoles = append([]string(nil), req.OperatorRoleARNs...)
		return testStackOutputs(testProjectID), nil
	})

	if _, err := runner.Run(context.Background()); err != nil {
		t.Fatalf("Run: %v", err)
	}
	if !OperatorRoleARNsEqual(gotRoles, []string{sharedRole}) {
		t.Fatalf("OperatorRoleARNs = %v, want [%q]", gotRoles, sharedRole)
	}
}

func TestRunner_DeployRoleAssumeFailure(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	repo := repository.NewWithPaths(
		filepath.Join(dir, "lvx-plan.yaml"),
		filepath.Join(dir, "lvx-state.yaml"),
	)
	plan := plantypes.Project{
		ID: testProjectID,
		Provider: plantypes.Provider{
			AWS: &plantypes.ProviderAWS{Region: "us-west-2"},
		},
	}
	writeTestPlan(t, repo, plan)

	runner := newTestRunner(repo, nil)
	runner.VerifyAssume = func(context.Context, string, string, string) (AWSIdentity, error) {
		return AWSIdentity{}, fmt.Errorf("%w: AccessDenied", ErrAutomationRoleAssume)
	}

	_, err := runner.Run(context.Background())
	if !errors.Is(err, ErrAutomationRoleAssume) {
		t.Fatalf("expected ErrAutomationRoleAssume, got %v", err)
	}
}
