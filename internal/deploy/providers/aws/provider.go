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
	"errors"
	"fmt"
	"os"
	"strings"

	"lvx-deploy/internal/awsapierr"
	"lvx-deploy/internal/clioutput"
	"lvx-deploy/internal/cloudbootstrap"
	"lvx-deploy/internal/defaults"
	"lvx-deploy/internal/deploy"
	"lvx-deploy/internal/deploy/deployment"
	"lvx-deploy/internal/deploy/providers/aws/clients"
	endpointdeploy "lvx-deploy/internal/deploy/providers/aws/endpoint"
	imagedeploy "lvx-deploy/internal/deploy/providers/aws/image"
	modeldeploy "lvx-deploy/internal/deploy/providers/aws/model"
	"lvx-deploy/internal/deploy/providers/aws/network"
	"lvx-deploy/internal/deploy/providers/aws/pullthrough"
	"lvx-deploy/internal/deploy/providers/aws/service"
	awstags "lvx-deploy/internal/deploy/providers/aws/tags"
	"lvx-deploy/internal/deploy/providers/aws/workers/imagebuild"
	"lvx-deploy/internal/deploy/providers/aws/workers/modelstaging"
	"lvx-deploy/internal/deploy/providers/aws/workers/shared"
	"lvx-deploy/internal/types"
	"lvx-deploy/internal/types/common"
	"lvx-deploy/internal/types/plan"
	"lvx-deploy/internal/types/state"

	awssdk "github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/acm"
	"github.com/aws/aws-sdk-go-v2/service/autoscaling"
	"github.com/aws/aws-sdk-go-v2/service/cloudwatchlogs"
	"github.com/aws/aws-sdk-go-v2/service/ec2"
	"github.com/aws/aws-sdk-go-v2/service/ecr"
	"github.com/aws/aws-sdk-go-v2/service/elasticloadbalancingv2"
	"github.com/aws/aws-sdk-go-v2/service/iam"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/aws-sdk-go-v2/service/secretsmanager"
	smtypes "github.com/aws/aws-sdk-go-v2/service/secretsmanager/types"
	"github.com/aws/aws-sdk-go-v2/service/sts"
	"github.com/aws/aws-sdk-go-v2/service/wafv2"
)

// Provider implements the CloudProvider interface for AWS.
type Provider struct {
	*modelstaging.ModelStager
	*imagebuild.ImageBuilder
	project *types.Project
	config  awssdk.Config

	// AWS SDK clients
	ec2Client            *ec2.Client
	elbv2Client          *elasticloadbalancingv2.Client
	acmClient            *acm.Client
	s3Client             *s3.Client
	iamClient            *iam.Client
	ecrClient            *ecr.Client
	autoscalingClient    *autoscaling.Client
	cloudwatchLogsClient *cloudwatchlogs.Client
	wafClient            *wafv2.Client

	// Test hooks - nil in production; injected in tests to avoid real AWS calls.
	modelQueueS3ClientFn      func(region string) shared.S3API
	findLiveWorkerFn          func(ctx context.Context, region, instanceID string) (string, error)
	launchModelWorkerFn       func(ctx context.Context, bucket, region, subnet, hfSecretARN string) (string, string, string, *state.WorkerInfra, error)
	registryURIFn             func(ctx context.Context, region string) (string, error)
	terminateStagingWorkersFn func(ctx context.Context, region string, instanceIDs []string) error
}

var (
	_ deploy.ModelStagingProvider = (*Provider)(nil)
	_ deploy.ImageBuildProvider   = (*Provider)(nil)
)

// NewProvider creates a new AWS provider.
func NewProvider(project *types.Project) (*Provider, error) {
	p := &Provider{project: project}
	p.ModelStager = modelstaging.New(modelstaging.Dependencies{
		Project: project,
		Region:  p.Region,
		S3Client: func(region string) shared.S3API {
			if p.modelQueueS3ClientFn != nil {
				return p.modelQueueS3ClientFn(region)
			}
			return s3.NewFromConfig(p.config, func(opts *s3.Options) { opts.Region = region })
		},
		FilterModels:         p.filterModelsNeedingStaging,
		ResetUnready:         p.resetUnreadySucceededModelTasks,
		PromoteReady:         promoteReadyQueuedModelTasks,
		FindLiveWorker:       p.findLiveWorker,
		WorkerGraceActive:    workerLaunchGraceActive,
		FailDeadWorker:       func(q *common.StagingQueue) { failRunningTasksOnDeadWorker(q, shared.DeadWorkerRunningTaskMessage) },
		NormalizeQueue:       normalizeActiveStagingQueue,
		OverlayProgress:      overlayRunningModelProgress,
		HuggingFaceSecretARN: p.huggingFaceSecretARN,
		LaunchWorker: func(ctx context.Context, bucket, region, subnet, secret string, infra *state.WorkerInfra, hooks *deployment.ModelStagingWorkerLaunchHooks) (string, string, string, *state.WorkerInfra, error) {
			if p.launchModelWorkerFn != nil {
				return p.launchModelWorkerFn(ctx, bucket, region, subnet, secret)
			}
			return p.launchProjectStagingWorker(ctx, bucket, region, subnet, secret, infra, hooks)
		},
	})
	p.ImageBuilder = imagebuild.New(imagebuild.Dependencies{
		Project: project,
		Region:  p.Region,
		S3Client: func(region string) shared.S3API {
			return s3.NewFromConfig(p.config, func(opts *s3.Options) { opts.Region = region })
		},
		EC2Client: func(region string) imagebuild.EC2API {
			return ec2.NewFromConfig(p.config, func(opts *ec2.Options) { opts.Region = region })
		},
		EnsureAuth: func(ctx context.Context, client shared.S3API, bucket string, architectures []string, hooks *deploy.LvxAuthUploadHooks) (deploy.LvxAuthBinaryResult, error) {
			return ensureLvxAuthBinariesUploaded(ctx, client, bucket, architectures, hooks)
		},
		EnsureCacheRule:        p.EnsureRuntimePullThroughCacheRule,
		RegistryURI:            p.ecrRegistryURI,
		FilterImages:           filterImagesNeedingBuild,
		ReadTask:               imagebuild.ReadBuildTask,
		WriteTask:              imagebuild.WriteBuildTask,
		PromoteTask:            promoteBuildTaskIfReady,
		WorkerGraceActive:      workerLaunchGraceActive,
		FindLiveWorker:         p.findLiveWorker,
		ReconcileWorker:        p.reconcileUnresponsiveImageBuildWorkerForImage,
		DockerHubRequiredError: dockerHubStagingRequiredError,
		HuggingFaceSecretARN:   p.huggingFaceSecretARN,
		LaunchWorker:           p.launchImageBuildWorker,
		MarkLaunchFailed:       markImageBuildWorkerLaunchFailed,
	})
	return p, nil
}

// Name returns the provider name.
func (p *Provider) Name() string {
	return "aws"
}

// Initialize sets up the AWS SDK clients.
func (p *Provider) Initialize(ctx context.Context) error {
	if p.project == nil {
		return fmt.Errorf("provider has no project configured")
	}

	planProj := plan.Project{
		ID:       p.project.ID,
		Name:     p.project.Name,
		Desc:     p.project.Desc,
		Provider: p.project.Provider,
		Meta:     p.project.Meta,
	}
	stateProj := state.Project{
		ID:       p.project.ID,
		Provider: p.project.StateProvider,
	}
	cfg, err := cloudbootstrap.PrepareDeployConfig(ctx, planProj, stateProj)
	if err != nil {
		return err
	}

	p.config = cfg

	// Construct and retain one typed client set for the prepared deploy session.
	regional, err := clients.New(cfg, cfg.Region)
	if err != nil {
		return fmt.Errorf("construct AWS regional clients: %w", err)
	}
	p.ec2Client = regional.EC2
	p.elbv2Client = regional.ELBV2
	p.acmClient = regional.ACM
	p.s3Client = regional.S3
	p.iamClient = regional.IAM
	p.ecrClient = regional.ECR
	p.autoscalingClient = regional.AutoScaling
	p.cloudwatchLogsClient = regional.CloudWatchLogs
	p.wafClient = regional.WAF

	return nil
}

// NetworkDeployer returns a network deployer for AWS.
func (p *Provider) NetworkDeployer(networkDef types.Network) deploy.NetworkDeployer {
	return network.NewDeployer(p, networkDef, p.networkClients)
}

// networkClients supplies region-scoped discovery and deletion capabilities.
func (p *Provider) networkClients(region string) (network.Clients, error) {
	if region == "" {
		region = p.config.Region
	}
	if region == p.config.Region && p.ec2Client != nil && p.elbv2Client != nil && p.s3Client != nil && p.wafClient != nil {
		return network.Clients{EC2Delete: p.ec2Client, EC2Foundation: p.ec2Client, EC2Edge: p.ec2Client, ELBV2Delete: p.elbv2Client, ELBEdge: p.elbv2Client, WAF: p.wafClient, S3Delete: p.s3Client}, nil
	}
	regional, err := clients.New(p.config, region)
	if err != nil {
		return network.Clients{}, err
	}
	return network.Clients{EC2Delete: regional.EC2, EC2Foundation: regional.EC2, EC2Edge: regional.EC2, ELBV2Delete: regional.ELBV2, ELBEdge: regional.ELBV2, WAF: regional.WAF, S3Delete: regional.S3}, nil
}

// ServiceDeployer returns a service deployer for AWS.
func (p *Provider) ServiceDeployer(srv types.Service) deploy.ServiceDeployer {
	return service.NewDeployer(p, srv, p.serviceClients)
}

// serviceClients supplies the narrow audit capabilities from a session-scoped
// client set, constructing a separate set only for another explicit region.
func (p *Provider) serviceClients(region string) (service.Clients, error) {
	if region == "" {
		region = p.config.Region
	}
	if region == p.config.Region && p.ec2Client != nil && p.elbv2Client != nil && p.iamClient != nil && p.autoscalingClient != nil && p.cloudwatchLogsClient != nil && p.s3Client != nil {
		return service.Clients{EC2: p.ec2Client, EC2Mutation: p.ec2Client, ELBV2: p.elbv2Client, ELBMutation: p.elbv2Client, IAM: p.iamClient, IAMMutation: p.iamClient, AutoScaling: p.autoscalingClient, ASGMutation: p.autoscalingClient, Logs: p.cloudwatchLogsClient, LogMutation: p.cloudwatchLogsClient, S3: p.s3Client, S3Mutation: p.s3Client}, nil
	}
	regional, err := clients.New(p.config, region)
	if err != nil {
		return service.Clients{}, err
	}
	return service.Clients{EC2: regional.EC2, EC2Mutation: regional.EC2, ELBV2: regional.ELBV2, ELBMutation: regional.ELBV2, IAM: regional.IAM, IAMMutation: regional.IAM, AutoScaling: regional.AutoScaling, ASGMutation: regional.AutoScaling, Logs: regional.CloudWatchLogs, LogMutation: regional.CloudWatchLogs, S3: regional.S3, S3Mutation: regional.S3}, nil
}

// EndpointDeployer returns an endpoint deployer for AWS.
func (p *Provider) EndpointDeployer(endpoint types.Endpoint, srv types.Service) deploy.EndpointDeployer {
	return endpointdeploy.NewDeployer(p, endpoint, srv)
}

// EndpointClients supplies endpoint-owned interfaces for the requested region.
func (p *Provider) EndpointClients(region string) (endpointdeploy.Clients, error) {
	if region == "" {
		region = p.config.Region
	}
	if region == p.config.Region && p.elbv2Client != nil && p.acmClient != nil {
		return endpointdeploy.Clients{Rules: p.elbv2Client, HTTPS: p.elbv2Client, ACM: p.acmClient}, nil
	}
	regional, err := clients.New(p.config, region)
	if err != nil {
		return endpointdeploy.Clients{}, err
	}
	return endpointdeploy.Clients{Rules: regional.ELBV2, HTTPS: regional.ELBV2, ACM: regional.ACM}, nil
}

// CheckServiceBootstrapHealth polls ELBv2 target health for the bootstrap watch UI.
func (p *Provider) CheckServiceBootstrapHealth(ctx context.Context, region, targetGroupARN string) (deploy.ServiceTargetHealthSnapshot, error) {
	if targetGroupARN == "" {
		return deploy.ServiceTargetHealthSnapshot{}, fmt.Errorf("target group ARN is required")
	}
	client := p.elbv2Client
	if region != "" && p.config.Region != region {
		client = elasticloadbalancingv2.NewFromConfig(p.config, func(opts *elasticloadbalancingv2.Options) {
			opts.Region = region
		})
	}
	return service.PollTargetHealth(ctx, client, targetGroupARN)
}

// CheckServiceASGDeletion polls Auto Scaling and EC2 until the ASG is gone and
// no ENIs remain on the service security group (safe to delete SG).
func (p *Provider) CheckServiceASGDeletion(ctx context.Context, region, asgName, securityGroupID string) (deploy.ServiceASGDeletionSnapshot, error) {
	asgClient := p.autoscalingClient
	ec2Client := p.ec2Client
	if region != "" && p.config.Region != region {
		asgClient = autoscaling.NewFromConfig(p.config, func(opts *autoscaling.Options) {
			opts.Region = region
		})
		ec2Client = ec2.NewFromConfig(p.config, func(opts *ec2.Options) {
			opts.Region = region
		})
	}
	return service.DescribeServiceDeleteDrain(ctx, asgClient, ec2Client, asgName, securityGroupID)
}

// Validate verifies that AWS credentials are configured correctly.
func (p *Provider) Validate(ctx context.Context) error {
	if defaults.E2EStubAWSEnabled() {
		return nil
	}
	// Make a simple API call to verify credentials
	_, err := p.ec2Client.DescribeRegions(ctx, &ec2.DescribeRegionsInput{})
	if err != nil {
		return fmt.Errorf("AWS credentials validation failed: %w", err)
	}
	return nil
}

// EC2 returns the EC2 client.
func (p *Provider) EC2() any {
	return p.ec2Client
}

// ELBV2 returns the Elastic Load Balancing v2 client.
func (p *Provider) ELBV2() any {
	return p.elbv2Client
}

// ACM returns the ACM client.
func (p *Provider) ACM() any {
	return p.acmClient
}

// S3 returns the S3 client.
func (p *Provider) S3() any {
	return p.s3Client
}

// Config returns the AWS SDK config.
func (p *Provider) Config() any {
	return p.config
}

// IAM returns the IAM client.
func (p *Provider) IAM() any {
	return p.iamClient
}

// AutoScaling returns the AutoScaling client.
func (p *Provider) AutoScaling() any {
	return p.autoscalingClient
}

// ECR returns the ECR client.
func (p *Provider) ECR() any {
	return p.ecrClient
}

// ProjectID returns the current LVX project ID.
func (p *Provider) ProjectID() string {
	if p.project == nil {
		return ""
	}

	return p.project.ID
}

// StagingBucket returns the project-scoped S3 staging bucket name from state.
func (p *Provider) StagingBucket() string {
	if p.project == nil || p.project.StateProvider.AWS == nil {
		return ""
	}
	return p.project.StateProvider.AWS.Storage.BucketName
}

// Region returns the AWS region from the project-level provider config.
func (p *Provider) Region() string {
	if p.project != nil && p.project.Provider.AWS != nil {
		return p.project.Provider.AWS.Region
	}
	return ""
}

// DockerHubUsername returns the Docker Hub username from the project-level credentials config.
func (p *Provider) DockerHubUsername() string {
	if p.project != nil {
		return p.project.Credentials.DockerHub.Username
	}
	return ""
}

func (p *Provider) huggingFaceToken() string {
	return strings.TrimSpace(os.Getenv(plan.EnvVarHuggingFaceToken))
}

func (p *Provider) huggingFaceSecretARN() string {
	if p.project == nil || p.project.StateProvider.AWS == nil {
		return ""
	}
	return p.project.StateProvider.AWS.Secrets.HuggingFace.CredentialsSecretARN
}

// EnsureProjectStagingBucket creates (or idempotently verifies) the project-scoped S3
// staging bucket and returns the bucket name and resolved AWS account ID.
func (p *Provider) EnsureProjectStagingBucket(ctx context.Context) (bucketName, accountID string, err error) {
	if p.project == nil {
		return "", "", fmt.Errorf("provider has no project configured")
	}

	region := p.Region()
	if region == "" {
		return "", "", fmt.Errorf("project AWS region is not configured")
	}

	// Resolve account ID via STS.
	identity, err := sts.NewFromConfig(p.config).GetCallerIdentity(ctx, &sts.GetCallerIdentityInput{})
	if err != nil {
		return "", "", fmt.Errorf("failed to resolve AWS account ID: %w", err)
	}
	accountID = strings.TrimSpace(awssdk.ToString(identity.Account))
	if accountID == "" {
		return "", "", fmt.Errorf("failed to resolve AWS account ID: empty account returned by STS")
	}

	bucketName, err = stagingBucketName(accountID, region, p.project.ID)
	if err != nil {
		return "", "", err
	}

	s3Client := s3.NewFromConfig(p.config, func(opts *s3.Options) {
		opts.Region = region
	})

	if err := ensureStagingBucket(ctx, s3Client, region, bucketName); err != nil {
		return "", "", err
	}

	tagMap := awstags.WithName(
		awstags.BuildLvxTagMap(awstags.Context{
			ProjectID:   p.project.ID,
			Component:   "project",
			ComponentID: p.project.ID,
			Resource:    "project_storage_bucket",
		}),
		bucketName,
	)
	if err := tagStagingBucket(ctx, s3Client, tagMap, bucketName); err != nil {
		return "", "", err
	}

	return bucketName, accountID, nil
}

// EnsureDockerHubSecret creates or updates the Secrets Manager secret for Docker Hub
// credentials used by ECR pull-through cache. Returns the secret ARN, or ("", nil)
// if Docker Hub is not configured.
func (p *Provider) EnsureDockerHubSecret(ctx context.Context) (string, error) {
	if p.project == nil || !p.project.Credentials.DockerHub.Configured() {
		return "", nil
	}
	username := p.project.Credentials.DockerHub.Username

	tokenEnv := plan.EnvVarDockerHubToken
	token := strings.TrimSpace(os.Getenv(tokenEnv))
	if token == "" {
		return "", fmt.Errorf(
			"Docker Hub username is configured (%s) but %s is not set.\n\n"+
				defaults.ProductDisplayName+" needs a Docker Hub personal access token to store credentials in AWS Secrets Manager.\n\n"+
				"  export %s=<your-dockerhub-pat>\n\n"+
				"Then run `lvx deploy` again.",
			username, tokenEnv, tokenEnv,
		)
	}

	var existing state.DockerHubSecret
	if p.project.StateProvider.AWS != nil {
		existing = p.project.StateProvider.AWS.Secrets.DockerHub
	}

	smClient := secretsmanager.NewFromConfig(p.config)
	arn, _, err := ensureDockerHubSecret(ctx, smClient, p.project.ID, username, token, existing)
	return arn, err
}

// EnsureRuntimePullThroughCacheRule reconciles the ECR pull-through cache rule used for
// Docker Hub runtime pull-through cache. refresh forces an update after the secret value
// changes so ECR reloads credentials stored under the same ARN.
func (p *Provider) EnsureRuntimePullThroughCacheRule(ctx context.Context, credentialsARN string, refresh bool) error {
	if credentialsARN == "" {
		return nil
	}
	region := p.Region()
	if region == "" {
		return fmt.Errorf("project AWS region is not configured")
	}
	ecrClient := ecr.NewFromConfig(p.config, func(opts *ecr.Options) {
		opts.Region = region
	})
	if p.project == nil || p.project.StateProvider.AWS == nil {
		return fmt.Errorf("project AWS account is not configured")
	}
	return pullthrough.EnsureRuntimeCache(ctx, ecrClient, p.project.StateProvider.AWS.AccountID, region, p.project.ID, pullthrough.RuleConfig{
		Prefix:             defaults.RuntimePullThroughCacheRulePrefix(p.project.ID),
		UpstreamURL:        defaults.DockerHubUpstreamRegistryURL,
		CredentialsARN:     credentialsARN,
		RefreshCredentials: refresh,
	})
}

// DeleteDockerHubSecret removes the Docker Hub credentials secret from Secrets Manager.
func (p *Provider) DeleteDockerHubSecret(ctx context.Context) error {
	if p.project == nil || p.project.StateProvider.AWS == nil {
		return nil
	}
	secrets := p.project.StateProvider.AWS.Secrets.DockerHub
	arns := dockerHubSecretARNsForDelete(secrets)
	if len(arns) == 0 {
		return nil
	}

	smClient := secretsmanager.NewFromConfig(p.config)
	if err := deleteDockerHubSecrets(ctx, smClient, arns); err != nil {
		return err
	}
	return nil
}

// EnsureHuggingFaceSecret creates or updates the project-level Secrets Manager secret
// for the Hugging Face API token. Returns the ARN, or "" if Hugging Face is not configured.
func (p *Provider) EnsureHuggingFaceSecret(ctx context.Context) (string, error) {
	if p.project == nil || !p.project.Credentials.HuggingFace.Configured() {
		return "", nil
	}

	tokenEnv := plan.EnvVarHuggingFaceToken
	token := strings.TrimSpace(os.Getenv(tokenEnv))
	if token == "" {
		return "", fmt.Errorf(
			"Hugging Face authentication is configured but %s is not set.\n\n"+
				defaults.ProductDisplayName+" needs a Hugging Face API token to store credentials in AWS Secrets Manager.\n\n"+
				"  export %s=<your-hf-token>\n\n"+
				"Then run `lvx deploy` again.",
			tokenEnv, tokenEnv,
		)
	}

	var existing state.HuggingFaceSecret
	if p.project.StateProvider.AWS != nil {
		existing = p.project.StateProvider.AWS.Secrets.HuggingFace
	}

	smClient := secretsmanager.NewFromConfig(p.config)
	arn, _, err := ensureProjectHuggingFaceSecret(ctx, smClient, p.project.ID, token, existing)
	return arn, err
}

// DeleteHuggingFaceSecret removes the project-level Hugging Face credentials secret.
func (p *Provider) DeleteHuggingFaceSecret(ctx context.Context) error {
	if p.project == nil || p.project.StateProvider.AWS == nil {
		return nil
	}
	arn := p.project.StateProvider.AWS.Secrets.HuggingFace.CredentialsSecretARN
	if arn == "" {
		return nil
	}

	smClient := secretsmanager.NewFromConfig(p.config)
	_, err := smClient.DeleteSecret(ctx, &secretsmanager.DeleteSecretInput{
		SecretId:                   awssdk.String(arn),
		ForceDeleteWithoutRecovery: awssdk.Bool(true),
	})
	if err != nil {
		var notFound *smtypes.ResourceNotFoundException
		if errors.As(err, &notFound) {
			return nil
		}
		return fmt.Errorf("failed to delete Hugging Face credentials secret: %w", err)
	}
	return nil
}

// DeployKey creates or updates the Secrets Manager secret for an API key component.
func (p *Provider) DeployKey(ctx context.Context, key types.Key, observer deploy.KeyDeployStepObserver) (*deploy.KeyDeployment, error) {
	deployer := NewKeyDeployer(p, key)
	deployer.SetDeployStepObserver(observer)
	return deployer.Deploy(ctx)
}

// DeleteKey removes the Secrets Manager secret for an API key component.
func (p *Provider) DeleteKey(ctx context.Context, key types.Key, observer deploy.KeyDeployStepObserver) error {
	deployer := NewKeyDeployer(p, key)
	deployer.SetDeployStepObserver(observer)
	return deployer.Delete(ctx)
}

// RotateKey replaces the Secrets Manager secret value for an API key component.
func (p *Provider) RotateKey(ctx context.Context, key types.Key, observer deploy.KeyDeployStepObserver) (*deploy.KeyDeployment, error) {
	deployer := NewKeyDeployer(p, key)
	deployer.SetDeployStepObserver(observer)
	return deployer.Rotate(ctx)
}

// DeleteModelArtifacts removes all objects under the model's S3 prefix
// ("models/{modelID}/") from the project staging bucket and purges queue tasks.
func (p *Provider) DeleteModelArtifacts(ctx context.Context, bucket, modelID string) error {
	return p.artifactManager().DeleteComponentS3(ctx, bucket, common.ComponentKindModel, modelID)
}

// ModelS3 supplies the scoped S3 read capability for model artifact audit.
func (p *Provider) ModelS3(region string) (modeldeploy.S3ListAPI, error) {
	if region == p.config.Region && p.s3Client != nil {
		return p.s3Client, nil
	}
	regional, err := clients.New(p.config, region)
	if err != nil {
		return nil, err
	}
	return regional.S3, nil
}

// DeleteModel runs journaled model artifact teardown.
func (p *Provider) DeleteModel(ctx context.Context, model state.Model, bucket string, observer deploy.ModelDeleteStepObserver) error {
	deployer := modeldeploy.NewDeleteDeployer(p, model, bucket)
	if observer != nil {
		deployer.SetDeleteStepObserver(modeldeploy.DeleteStepObserver(observer))
	}
	if err := deployer.Delete(ctx); err != nil {
		return err
	}
	p.cleanupStagingCloudWatchLogs(ctx, model.ID, defaults.CloudWatchModelStagingLogGroup(p.ProjectID()), remainingModels(p.project, model.ID))
	return nil
}

// ImageClients supplies scoped EC2 and S3 interfaces for image cleanup.
func (p *Provider) ImageClients(region string) (imagedeploy.Clients, error) {
	if region == p.config.Region && p.ec2Client != nil && p.s3Client != nil {
		return imagedeploy.Clients{EC2: p.ec2Client, S3: p.s3Client}, nil
	}
	regional, err := clients.New(p.config, region)
	if err != nil {
		return imagedeploy.Clients{}, err
	}
	return imagedeploy.Clients{EC2: regional.EC2, S3: regional.S3}, nil
}

// DeleteImage deregisters the built AMI and purges S3 build artifacts for an image.
func (p *Provider) DeleteImage(ctx context.Context, image state.Image, region, bucket string, observer deploy.ImageDeleteStepObserver) error {
	if err := p.terminateImageBuildWorker(ctx, region, image); err != nil {
		return err
	}
	deployer := imagedeploy.NewDeleteDeployer(p, image, region, bucket)
	if observer != nil {
		deployer.SetDeleteStepObserver(imagedeploy.DeleteStepObserver(observer))
	}
	if err := deployer.Delete(ctx); err != nil {
		return err
	}
	p.cleanupStagingCloudWatchLogs(ctx, image.ID, defaults.CloudWatchImageBuildLogGroup(p.ProjectID()), remainingImages(p.project, image.ID))
	return nil
}

func (p *Provider) terminateImageBuildWorker(ctx context.Context, region string, image state.Image) error {
	if image.Build.Worker == nil {
		return nil
	}
	instanceID := strings.TrimSpace(image.Build.Worker.InstanceID)
	if instanceID == "" {
		return nil
	}
	err := p.terminateStagingWorkerInstances(ctx, region, []string{instanceID})
	if err != nil && awsapierr.NotFound(err) {
		return nil
	}
	return err
}

// PurgeImageBuildArtifacts removes the per-image build task and heartbeat objects.
func (p *Provider) PurgeImageBuildArtifacts(ctx context.Context, bucket, imageID string) error {
	return p.artifactManager().DeleteComponentS3(ctx, bucket, common.ComponentKindImage, imageID)
}

// DeleteProjectShell tears down project-scoped shell resources.
func (p *Provider) DeleteProjectShell(ctx context.Context, stateProj *state.Project, observer deploy.ProjectShellDeleteStepObserver) error {
	deployer := NewShellDeleteDeployer(p, stateProj)
	if observer != nil {
		deployer.SetDeleteStepObserver(ProjectShellDeleteStepObserver(observer))
	}
	return deployer.Delete(ctx)
}

func (p *Provider) cleanupStagingCloudWatchLogs(ctx context.Context, assetID, logGroup string, remaining int) {
	if p == nil || assetID == "" || logGroup == "" {
		return
	}
	if err := cleanupAssetCloudWatchLogs(ctx, p.config, p.Region(), logGroup, assetID, remaining == 0); err != nil {
		clioutput.WarnNotice(ctx, "could not clean up CloudWatch logs for %s: %v", assetID, err)
	}
}
