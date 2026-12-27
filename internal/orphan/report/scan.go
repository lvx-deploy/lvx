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
	"fmt"
	"strings"

	"lvx-deploy/internal/cloudbootstrap"
	"lvx-deploy/internal/orphan"
	orphanaws "lvx-deploy/internal/orphan/aws"
	"lvx-deploy/internal/repository"
	plantypes "lvx-deploy/internal/types/plan"
	"lvx-deploy/internal/types/state"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/acm"
	"github.com/aws/aws-sdk-go-v2/service/autoscaling"
	"github.com/aws/aws-sdk-go-v2/service/cloudformation"
	"github.com/aws/aws-sdk-go-v2/service/ec2"
	"github.com/aws/aws-sdk-go-v2/service/elasticloadbalancingv2"
	"github.com/aws/aws-sdk-go-v2/service/iam"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/aws-sdk-go-v2/service/secretsmanager"
)

// AWSClients holds regional AWS clients used for orphan scan and prune delete.
type AWSClients struct {
	EC2    *ec2.Client
	ELBV2  *elasticloadbalancingv2.Client
	S3     *s3.Client
	ASG    *autoscaling.Client
	IAM    *iam.Client
	SM     *secretsmanager.Client
	ACM    *acm.Client
	Config aws.Config
}

// ScanContext is project + AWS state shared by lvx project audit and lvx project prune.
type ScanContext struct {
	Plan             plantypes.Project
	State            state.Project
	ProjectID        string
	ProjectName      string
	AccountID        string
	Profile          string
	Region           string
	NetworkResources orphanaws.NetworkResources
	Clients          AWSClients
	// PostTeardown is true when the project automation role has already been
	// removed and this scan is using the operator's AWS session.
	PostTeardown bool
}

type scanSession struct {
	profile      string
	config       aws.Config
	postTeardown bool
}

type scanSessionDeps struct {
	openAutomationSession func(context.Context, plantypes.Project, state.Project) (cloudbootstrap.AWSSession, error)
	loadOperatorConfig    func(context.Context, string, string) (aws.Config, error)
	resolveIdentity       func(context.Context, aws.Config) (cloudbootstrap.AWSIdentity, error)
	verifyCredentials     func(context.Context, aws.Config) error
}

var defaultScanSessionDeps = scanSessionDeps{
	openAutomationSession: cloudbootstrap.OpenAWSSessionFromProjects,
	loadOperatorConfig:    cloudbootstrap.LoadOperatorAWSConfig,
	resolveIdentity:       cloudbootstrap.ResolveAWSIdentityFromConfig,
	verifyCredentials:     VerifyScanCredentials,
}

// OpenScan loads the project, opens an AWS session, and prepares the orphan scanner inputs.
func OpenScan(ctx context.Context, repo repository.Repository) (*ScanContext, error) {
	stateProject, planProject, err := repository.ReadBothProjectsForAWS(repo)
	if err != nil {
		return nil, err
	}
	session, err := resolveScanSession(ctx, planProject, stateProject, defaultScanSessionDeps)
	if err != nil {
		return nil, err
	}

	cfg := session.config

	projectID := strings.TrimSpace(planProject.ID)

	if _, err := repository.MergeProjects(planProject, stateProject); err != nil {
		return nil, err
	}

	networkResources := orphanaws.NetworkResourcesFromState(stateProject)

	clients := AWSClients{
		EC2:    ec2.NewFromConfig(cfg),
		ELBV2:  elasticloadbalancingv2.NewFromConfig(cfg),
		S3:     s3.NewFromConfig(cfg),
		ASG:    autoscaling.NewFromConfig(cfg),
		IAM:    iam.NewFromConfig(cfg),
		SM:     secretsmanager.NewFromConfig(cfg),
		ACM:    acm.NewFromConfig(cfg),
		Config: cfg,
	}

	accountID := ""
	if stateProject.Provider.AWS != nil {
		accountID = strings.TrimSpace(stateProject.Provider.AWS.AccountID)
	}

	return &ScanContext{
		Plan:             planProject,
		State:            stateProject,
		ProjectID:        projectID,
		ProjectName:      strings.TrimSpace(planProject.Name),
		AccountID:        accountID,
		Profile:          session.profile,
		Region:           cfg.Region,
		NetworkResources: networkResources,
		Clients:          clients,
		PostTeardown:     session.postTeardown,
	}, nil
}

func resolveScanSession(
	ctx context.Context,
	planProject plantypes.Project,
	stateProject state.Project,
	deps scanSessionDeps,
) (scanSession, error) {
	if err := validateScanSessionDeps(deps); err != nil {
		return scanSession{}, err
	}
	awsState := stateProject.Provider.AWS
	if awsState != nil && strings.TrimSpace(awsState.AutomationRoleARN) != "" {
		opened, err := deps.openAutomationSession(ctx, planProject, stateProject)
		if err != nil {
			return scanSession{}, err
		}
		if err := deps.verifyCredentials(ctx, opened.Config); err != nil {
			return scanSession{}, err
		}
		return scanSession{
			profile: opened.Profile,
			config:  opened.Config,
		}, nil
	}

	if !postTeardownOperatorScanEligible(stateProject) {
		_, err := cloudbootstrap.EnsureBootstrapped(stateProject)
		return scanSession{}, err
	}

	profile := repository.ResolveAWSProfile(planProject)
	region := repository.AWSRegionFromPlan(planProject)
	cfg, err := deps.loadOperatorConfig(ctx, profile, region)
	if err != nil {
		return scanSession{}, err
	}
	if err := deps.verifyCredentials(ctx, cfg); err != nil {
		return scanSession{}, err
	}
	identity, err := deps.resolveIdentity(ctx, cfg)
	if err != nil {
		return scanSession{}, err
	}
	if cloudbootstrap.IsRootCallerARN(identity.CallerARN) {
		return scanSession{}, cloudbootstrap.ErrRootCredentials
	}
	binding := cloudbootstrap.BootstrapBinding{AccountID: strings.TrimSpace(awsState.AccountID)}
	if err := cloudbootstrap.VerifyOperatorAccount(binding, identity.AccountID); err != nil {
		return scanSession{}, err
	}

	return scanSession{
		profile:      profile,
		config:       cfg,
		postTeardown: true,
	}, nil
}

// postTeardownOperatorScanEligible restricts the operator-session fallback to
// a project that was previously account-bound and whose local state shows a
// completed project-shell teardown. A merely missing or hand-edited automation
// role must continue to fail the normal bootstrap guard.
func postTeardownOperatorScanEligible(project state.Project) bool {
	awsState := project.Provider.AWS
	if awsState == nil || strings.TrimSpace(awsState.AccountID) == "" {
		return false
	}
	if strings.TrimSpace(awsState.AutomationRoleARN) != "" ||
		strings.TrimSpace(awsState.BootstrapStackName) != "" ||
		strings.TrimSpace(awsState.BootstrapTemplateVersion) != "" ||
		strings.TrimSpace(awsState.SessionRoleARN) != "" ||
		strings.TrimSpace(awsState.SessionInstanceProfileARN) != "" ||
		len(awsState.OperatorRoleARNs) != 0 {
		return false
	}
	if len(project.Models) != 0 || len(project.Images) != 0 || len(project.Services) != 0 ||
		len(project.Endpoints) != 0 || len(project.Keys) != 0 {
		return false
	}
	if project.Network.Status != "" || project.Network.AWS != nil {
		return false
	}
	if !state.DockerHubSecretEmpty(awsState.Secrets.DockerHub) ||
		!state.HuggingFaceSecretEmpty(awsState.Secrets.HuggingFace) {
		return false
	}
	if strings.TrimSpace(awsState.Storage.BucketName) != "" ||
		awsState.Storage.DeployJournal != nil ||
		!state.ComponentMetaEmpty(awsState.Storage.Meta) ||
		!stagingWorkersEmpty(awsState.TempEC2Workers) ||
		!workerInfraEmpty(awsState.ModelWorkerInfra) ||
		!workerInfraEmpty(awsState.ImageBuildWorkerInfra) {
		return false
	}
	return true
}

func stagingWorkersEmpty(workers state.StagingWorkers) bool {
	queue := workers.ModelStaging
	return queue.Version == 0 && strings.TrimSpace(queue.ID) == "" && queue.Type == "" &&
		queue.Worker == nil && len(queue.Tasks) == 0 &&
		queue.CreatedAt == nil && queue.UpdatedAt == nil
}

func workerInfraEmpty(infra state.WorkerInfra) bool {
	return strings.TrimSpace(infra.IAMRoleName) == "" &&
		strings.TrimSpace(infra.InstanceProfileName) == "" &&
		strings.TrimSpace(infra.SGID) == "" && infra.WorkerLaunchCount == 0
}

func validateScanSessionDeps(deps scanSessionDeps) error {
	if deps.openAutomationSession == nil || deps.loadOperatorConfig == nil ||
		deps.resolveIdentity == nil || deps.verifyCredentials == nil {
		return fmt.Errorf("scan session dependencies are incomplete")
	}
	return nil
}

// RunOrphanScan scans for orphaned resources (full project or one component ID).
func (sc *ScanContext) RunOrphanScan(ctx context.Context, componentID string) (*orphan.ScanResult, error) {
	merged, err := repository.MergeProjects(sc.Plan, sc.State)
	if err != nil {
		return nil, err
	}

	networkPresent := sc.State.Network.Deployed()
	claims := orphanaws.ClaimSetsFromState(sc.State)

	scanner, err := orphanaws.NewScannerWithAll(
		sc.ProjectID, sc.Clients.Config.Region,
		networkPresent, sc.NetworkResources, orphanaws.ProjectResourcesFromMergedState(merged, sc.State),
		claims,
		sc.Clients.EC2, sc.Clients.ELBV2, sc.Clients.S3, sc.Clients.ASG, sc.Clients.IAM, sc.Clients.SM,
	)
	if err != nil {
		return nil, err
	}
	scanner = scanner.WithACM(sc.Clients.ACM)
	if operatorCfg, opErr := cloudbootstrap.LoadOperatorAWSConfig(ctx, sc.Profile, sc.Clients.Config.Region); opErr == nil {
		scanner = scanner.WithCFN(cloudformation.NewFromConfig(operatorCfg))
	}

	componentID = strings.TrimSpace(componentID)
	if componentID != "" {
		return scanner.ScanByComponentID(ctx, componentID)
	}
	return scanner.Scan(ctx)
}
