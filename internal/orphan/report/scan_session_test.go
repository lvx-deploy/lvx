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

package report

import (
	"context"
	"errors"
	"testing"

	"lvx-deploy/internal/cloudbootstrap"
	plantypes "lvx-deploy/internal/types/plan"
	"lvx-deploy/internal/types/state"

	"github.com/aws/aws-sdk-go-v2/aws"
)

func TestResolveScanSessionUsesAutomationRoleWhenPresent(t *testing.T) {
	planProject := scanTestPlan()
	stateProject := scanTestState()
	stateProject.Provider.AWS.AutomationRoleARN = "arn:aws:iam::123456789012:role/LvxDeployAutomationRole"

	opened := false
	verified := false
	deps := scanSessionDeps{
		openAutomationSession: func(_ context.Context, gotPlan plantypes.Project, gotState state.Project) (cloudbootstrap.AWSSession, error) {
			opened = true
			if gotPlan.ID != planProject.ID || gotState.ID != stateProject.ID {
				t.Fatal("automation session received the wrong project")
			}
			return cloudbootstrap.AWSSession{
				Plan:    gotPlan,
				State:   gotState,
				Profile: "deploy-profile",
				Region:  "us-west-2",
				Config:  aws.Config{Region: "us-west-2"},
			}, nil
		},
		loadOperatorConfig: func(context.Context, string, string) (aws.Config, error) {
			t.Fatal("operator config must not be loaded for an active project")
			return aws.Config{}, nil
		},
		resolveIdentity: func(context.Context, aws.Config) (cloudbootstrap.AWSIdentity, error) {
			t.Fatal("operator identity must not be resolved for an active project")
			return cloudbootstrap.AWSIdentity{}, nil
		},
		verifyCredentials: func(context.Context, aws.Config) error {
			verified = true
			return nil
		},
	}

	got, err := resolveScanSession(context.Background(), planProject, stateProject, deps)
	if err != nil {
		t.Fatalf("resolve scan session: %v", err)
	}
	if !opened || !verified {
		t.Fatal("expected automation session open and credential verification")
	}
	if got.postTeardown {
		t.Fatal("active project must not use post-teardown operator credentials")
	}
	if got.profile != "deploy-profile" {
		t.Fatalf("profile = %q, want deploy-profile", got.profile)
	}
}

func TestResolveScanSessionUsesOperatorCredentialsAfterTeardown(t *testing.T) {
	planProject := scanTestPlan()
	stateProject := scanTestState()
	loaded := false
	verified := false
	deps := scanSessionDeps{
		openAutomationSession: func(context.Context, plantypes.Project, state.Project) (cloudbootstrap.AWSSession, error) {
			t.Fatal("automation session must not be opened after teardown")
			return cloudbootstrap.AWSSession{}, nil
		},
		loadOperatorConfig: func(_ context.Context, _ string, region string) (aws.Config, error) {
			loaded = true
			if region != "us-west-2" {
				t.Fatalf("region = %q, want us-west-2", region)
			}
			return aws.Config{Region: region}, nil
		},
		resolveIdentity: func(context.Context, aws.Config) (cloudbootstrap.AWSIdentity, error) {
			return cloudbootstrap.AWSIdentity{
				AccountID: "123456789012",
				CallerARN: "arn:aws:iam::123456789012:role/operator",
			}, nil
		},
		verifyCredentials: func(context.Context, aws.Config) error {
			verified = true
			return nil
		},
	}

	got, err := resolveScanSession(context.Background(), planProject, stateProject, deps)
	if err != nil {
		t.Fatalf("resolve scan session: %v", err)
	}
	if !loaded || !verified {
		t.Fatal("expected operator config load and credential verification")
	}
	if !got.postTeardown {
		t.Fatal("expected post-teardown operator session")
	}
	if got.config.Region != "us-west-2" {
		t.Fatalf("config region = %q, want us-west-2", got.config.Region)
	}
}

func TestResolveScanSessionRejectsUnsafeOperatorFallback(t *testing.T) {
	planProject := scanTestPlan()
	stateProject := scanTestState()
	stateProject.Services = []state.Service{{}}

	deps := scanSessionDeps{
		openAutomationSession: func(context.Context, plantypes.Project, state.Project) (cloudbootstrap.AWSSession, error) {
			t.Fatal("automation session must not be opened without its role")
			return cloudbootstrap.AWSSession{}, nil
		},
		loadOperatorConfig: func(context.Context, string, string) (aws.Config, error) {
			t.Fatal("operator config must not be loaded while component state remains")
			return aws.Config{}, nil
		},
		resolveIdentity: func(context.Context, aws.Config) (cloudbootstrap.AWSIdentity, error) {
			return cloudbootstrap.AWSIdentity{}, nil
		},
		verifyCredentials: func(context.Context, aws.Config) error { return nil },
	}

	_, err := resolveScanSession(context.Background(), planProject, stateProject, deps)
	if !errors.Is(err, cloudbootstrap.ErrNotBootstrapped) {
		t.Fatalf("expected bootstrap guard, got %v", err)
	}
}

func TestResolveScanSessionValidatesPostTeardownIdentity(t *testing.T) {
	tests := []struct {
		name     string
		identity cloudbootstrap.AWSIdentity
		check    func(error) bool
	}{
		{
			name: "account mismatch",
			identity: cloudbootstrap.AWSIdentity{
				AccountID: "999999999999",
				CallerARN: "arn:aws:iam::999999999999:role/operator",
			},
			check: cloudbootstrap.IsAccountMismatch,
		},
		{
			name: "root credentials",
			identity: cloudbootstrap.AWSIdentity{
				AccountID: "123456789012",
				CallerARN: "arn:aws:iam::123456789012:root",
			},
			check: func(err error) bool { return errors.Is(err, cloudbootstrap.ErrRootCredentials) },
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			deps := scanSessionDeps{
				openAutomationSession: func(context.Context, plantypes.Project, state.Project) (cloudbootstrap.AWSSession, error) {
					return cloudbootstrap.AWSSession{}, errors.New("unexpected automation session")
				},
				loadOperatorConfig: func(_ context.Context, _ string, region string) (aws.Config, error) {
					return aws.Config{Region: region}, nil
				},
				resolveIdentity:   func(context.Context, aws.Config) (cloudbootstrap.AWSIdentity, error) { return tc.identity, nil },
				verifyCredentials: func(context.Context, aws.Config) error { return nil },
			}
			_, err := resolveScanSession(context.Background(), scanTestPlan(), scanTestState(), deps)
			if !tc.check(err) {
				t.Fatalf("unexpected error: %v", err)
			}
		})
	}
}

func TestPostTeardownOperatorScanEligibleRequiresClearedCloudState(t *testing.T) {
	base := scanTestState()
	if !postTeardownOperatorScanEligible(base) {
		t.Fatal("expected cleared, previously bound state to be eligible")
	}

	tests := []struct {
		name   string
		mutate func(*state.Project)
	}{
		{"missing account binding", func(p *state.Project) { p.Provider.AWS.AccountID = "" }},
		{"automation role", func(p *state.Project) { p.Provider.AWS.AutomationRoleARN = "arn:role" }},
		{"bootstrap stack", func(p *state.Project) { p.Provider.AWS.BootstrapStackName = "stack" }},
		{"network state", func(p *state.Project) { p.Network.Status = state.NetworkStatusReady }},
		{"model state", func(p *state.Project) { p.Models = []state.Model{{}} }},
		{"image state", func(p *state.Project) { p.Images = []state.Image{{}} }},
		{"service state", func(p *state.Project) { p.Services = []state.Service{{}} }},
		{"endpoint state", func(p *state.Project) { p.Endpoints = []state.Endpoint{{}} }},
		{"key state", func(p *state.Project) { p.Keys = []state.Key{{}} }},
		{"storage state", func(p *state.Project) { p.Provider.AWS.Storage.BucketName = "bucket" }},
		{"staging queue", func(p *state.Project) { p.Provider.AWS.TempEC2Workers.ModelStaging.ID = "queue" }},
		{"worker state", func(p *state.Project) { p.Provider.AWS.ModelWorkerInfra.SGID = "sg-1" }},
		{"image worker state", func(p *state.Project) { p.Provider.AWS.ImageBuildWorkerInfra.SGID = "sg-2" }},
		{"credential state", func(p *state.Project) { p.Provider.AWS.Secrets.DockerHub.CredentialsSecretARN = "arn:secret" }},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			project := scanTestState()
			tc.mutate(&project)
			if postTeardownOperatorScanEligible(project) {
				t.Fatal("expected operator fallback to be rejected")
			}
		})
	}
}

func scanTestPlan() plantypes.Project {
	return plantypes.Project{
		ID:   "prj-test1234",
		Name: "qualification",
		Provider: plantypes.Provider{AWS: &plantypes.ProviderAWS{
			Region:  "us-west-2",
			Profile: "operator-profile",
		}},
	}
}

func scanTestState() state.Project {
	return state.Project{
		ID:   "prj-test1234",
		Name: "qualification",
		Provider: state.ProjectProvider{AWS: &state.ProviderAWS{
			Region:    "us-west-2",
			AccountID: "123456789012",
		}},
	}
}
