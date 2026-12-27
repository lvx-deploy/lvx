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
	"fmt"
	"strings"
	"time"

	"lvx-deploy/internal/awsapierr"
	"lvx-deploy/internal/cloudbootstrap"
	"lvx-deploy/internal/defaults"
	deployment "lvx-deploy/internal/deploy/deployment"
	"lvx-deploy/internal/deploy/providers/aws/artifacts"
	"lvx-deploy/internal/repository"
	"lvx-deploy/internal/types"
	plantypes "lvx-deploy/internal/types/plan"
	"lvx-deploy/internal/types/state"

	awssdk "github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/cloudwatchlogs"
	"github.com/aws/aws-sdk-go-v2/service/ec2"
	"github.com/aws/aws-sdk-go-v2/service/iam"
	"github.com/aws/aws-sdk-go-v2/service/s3"
)

const ()

// ProjectShellDeleteStepObserver receives project shell delete step transitions.
type ProjectShellDeleteStepObserver func(event deployment.StepEvent) error

type projectShellDeleteStep struct {
	key  string
	name string
	fn   func(context.Context) error
}

type workerIAMTarget struct {
	roleName    string
	profileName string
}

// ShellDeleteDeployer removes project-scoped shell resources (workers, IAM, S3 bucket).
type ShellDeleteDeployer struct {
	provider     *Provider
	stateProj    *state.Project
	stepObserver ProjectShellDeleteStepObserver

	workerSGIDs        []string
	workerIAM          []workerIAMTarget
	bucketName         string
	region             string
	projectID          string
	profile            string
	bootstrapStackName string

	bootstrapStackDeleter cloudbootstrap.StackDeleter
	drainFn               func(context.Context, *state.Project) error
	bucketExistsFn        func(context.Context) (bool, error)
	bucketEmptyFn         func(context.Context) (bool, error)
}

// NewShellDeleteDeployer creates a deployer for project shell teardown.
func NewShellDeleteDeployer(provider *Provider, stateProj *state.Project) *ShellDeleteDeployer {
	d := &ShellDeleteDeployer{
		provider:  provider,
		stateProj: stateProj,
		drainFn:   provider.DrainStagingWorkers,
	}
	if provider != nil {
		d.projectID = provider.ProjectID()
	}
	if stateProj != nil && stateProj.Provider.AWS != nil {
		awsState := stateProj.Provider.AWS
		d.workerSGIDs = collectWorkerSGIDs(awsState)
		d.workerIAM = collectWorkerIAMTargets(awsState)
		d.bucketName = strings.TrimSpace(awsState.Storage.BucketName)
		d.region = strings.TrimSpace(awsState.Region)
		d.bootstrapStackName = strings.TrimSpace(awsState.BootstrapStackName)
		if d.region == "" && provider != nil {
			d.region = provider.Region()
		}
	}
	if d.bootstrapStackName == "" && stateProj != nil && stateProj.Provider.AWS != nil {
		if strings.TrimSpace(stateProj.Provider.AWS.AutomationRoleARN) != "" && d.projectID != "" {
			d.bootstrapStackName = cloudbootstrap.BootstrapStackName(d.projectID)
		}
	}
	if provider != nil && provider.project != nil {
		planProj := plantypes.Project{
			ID:       provider.project.ID,
			Provider: provider.project.Provider,
		}
		d.profile = repository.ResolveAWSProfile(planProj)
	}
	return d
}

// SetDeleteStepObserver registers a callback for step transitions.
func (d *ShellDeleteDeployer) SetDeleteStepObserver(observer ProjectShellDeleteStepObserver) {
	d.stepObserver = observer
}

// Delete tears down project shell resources. Idempotent when resources are already gone.
func (d *ShellDeleteDeployer) Delete(ctx context.Context) error {
	d.ensureBucketNameResolved()

	auditReady := d.auditDeleteReadiness(ctx)

	steps := d.deleteSteps()
	for _, step := range steps {
		if step.fn == nil {
			return fmt.Errorf("missing execute binding for project step %s", step.key)
		}
		if _, ok := auditReady[step.key]; !ok {
			return fmt.Errorf("missing readiness binding for project step %s", step.key)
		}
	}
	for _, step := range steps {
		if auditReady[step.key] {
			if err := d.emitStepEvent(ctx, step.key, step.name, state.StatusSkipped, deployment.StepSkipReasonAlreadyRemoved, ""); err != nil {
				return fmt.Errorf("failed to emit skipped step event for %s: %w", step.key, err)
			}
			continue
		}

		if err := d.emitStepEvent(ctx, step.key, step.name, state.StatusRunning, "", ""); err != nil {
			return fmt.Errorf("failed to emit running step event for %s: %w", step.key, err)
		}

		if err := step.fn(ctx); err != nil {
			if observerErr := d.emitStepEvent(ctx, step.key, step.name, state.StatusFailed, "", err.Error()); observerErr != nil {
				return fmt.Errorf("failed to emit failed step event for %s: %w", step.key, observerErr)
			}
			return err
		}

		if err := d.emitStepEvent(ctx, step.key, step.name, state.StatusSuccess, "", ""); err != nil {
			return fmt.Errorf("failed to emit success step event for %s: %w", step.key, err)
		}
	}

	if err := d.emitStepEvent(ctx, types.StepAWSProjectDeleteComplete, types.ProjectStepDisplayName[types.StepAWSProjectDeleteComplete], state.StatusSuccess, "", ""); err != nil {
		return err
	}

	clearProjectShellState(d.stateProj)
	clearBootstrapState(d.stateProj)
	return nil
}

func (d *ShellDeleteDeployer) deleteSteps() []projectShellDeleteStep {
	bindings := map[string]func(context.Context) error{
		types.StepAWSProjectStagingDrain:         d.drainStagingWorkers,
		types.StepAWSProjectWorkerSGDelete:       d.deleteWorkerSecurityGroups,
		types.StepAWSProjectWorkerIAMDelete:      d.deleteWorkerIAM,
		types.StepAWSProjectLogsDelete:           d.deleteStagingLogGroups,
		types.StepAWSProjectRuntimeCacheDelete:   d.deleteRuntimePullThroughCache,
		types.StepAWSProjectStorageEmpty:         d.emptyStagingBucket,
		types.StepAWSProjectStorageDelete:        d.deleteStagingBucket,
		types.StepAWSProjectBootstrapStackDelete: d.deleteBootstrapStack,
	}
	var steps []projectShellDeleteStep
	for _, descriptor := range types.ProjectSteps.Steps(types.StepSequenceDelete) {
		if descriptor.Phase == types.StepPhaseLifecycle {
			continue
		}
		steps = append(steps, projectShellDeleteStep{key: descriptor.Key, name: descriptor.Name, fn: bindings[descriptor.Key]})
	}
	return steps
}

func (d *ShellDeleteDeployer) auditDeleteReadiness(ctx context.Context) map[string]bool {
	d.ensureBucketNameResolved()

	noWorkerInfra := len(d.workerSGIDs) == 0 && len(d.workerIAM) == 0
	readiness := map[string]bool{
		types.StepAWSProjectDeleteStart:          true,
		types.StepAWSProjectDeleteComplete:       true,
		types.StepAWSProjectStagingDrain:         d.bucketName == "" && noWorkerInfra,
		types.StepAWSProjectWorkerSGDelete:       len(d.workerSGIDs) == 0,
		types.StepAWSProjectWorkerIAMDelete:      len(d.workerIAM) == 0,
		types.StepAWSProjectLogsDelete:           d.projectID == "",
		types.StepAWSProjectRuntimeCacheDelete:   d.projectID == "",
		types.StepAWSProjectStorageEmpty:         d.bucketName == "",
		types.StepAWSProjectStorageDelete:        d.bucketName == "",
		types.StepAWSProjectBootstrapStackDelete: d.bootstrapStackName == "",
	}
	if d.bucketName == "" {
		return readiness
	}

	existsFn := d.stagingBucketExists
	if d.bucketExistsFn != nil {
		existsFn = d.bucketExistsFn
	}
	exists, err := existsFn(ctx)
	if err != nil {
		// Audit errors must not skip destructive steps - run empty/delete and surface failures.
		readiness[types.StepAWSProjectStorageEmpty] = false
		readiness[types.StepAWSProjectStorageDelete] = false
		return readiness
	}
	if !exists {
		readiness[types.StepAWSProjectStorageEmpty] = true
		readiness[types.StepAWSProjectStorageDelete] = true
		return readiness
	}

	emptyFn := d.stagingBucketEmpty
	if d.bucketEmptyFn != nil {
		emptyFn = d.bucketEmptyFn
	}
	empty, err := emptyFn(ctx)
	if err == nil && empty {
		readiness[types.StepAWSProjectStorageEmpty] = true
	}
	readiness[types.StepAWSProjectStorageDelete] = false
	return readiness
}

func (d *ShellDeleteDeployer) ensureBucketNameResolved() {
	if strings.TrimSpace(d.bucketName) != "" {
		return
	}
	projectID := strings.TrimSpace(d.projectID)
	if projectID == "" && d.stateProj != nil {
		projectID = strings.TrimSpace(d.stateProj.ID)
	}
	if projectID == "" || d.stateProj == nil || d.stateProj.Provider.AWS == nil {
		return
	}
	accountID := strings.TrimSpace(d.stateProj.Provider.AWS.AccountID)
	region := strings.TrimSpace(d.region)
	if region == "" {
		region = strings.TrimSpace(d.stateProj.Provider.AWS.Region)
	}
	name, err := stagingBucketName(accountID, region, projectID)
	if err != nil {
		return
	}
	d.bucketName = name
}

func (d *ShellDeleteDeployer) drainStagingWorkers(ctx context.Context) error {
	if d.drainFn == nil || d.stateProj == nil {
		return nil
	}
	return d.drainFn(ctx, d.stateProj)
}

func (d *ShellDeleteDeployer) deleteWorkerSecurityGroups(ctx context.Context) error {
	if d.provider == nil || d.stateProj == nil {
		return nil
	}
	vpcID := projectVPCIDFromState(d.stateProj)
	projectID := strings.TrimSpace(d.stateProj.ID)
	region := strings.TrimSpace(d.region)
	if region == "" && d.stateProj.Provider.AWS != nil {
		region = strings.TrimSpace(d.stateProj.Provider.AWS.Region)
	}
	if vpcID == "" || projectID == "" || region == "" {
		return nil
	}
	return d.provider.deleteProjectSecurityGroupsInVPC(ctx, region, vpcID, projectID, d.workerSGIDs)
}

func (d *ShellDeleteDeployer) deleteWorkerIAM(ctx context.Context) error {
	if len(d.workerIAM) == 0 {
		return nil
	}
	iamClient, err := d.newIAMClient()
	if err != nil {
		return err
	}
	for _, target := range d.workerIAM {
		if err := deleteWorkerIAMRole(ctx, iamClient, target.roleName, target.profileName); err != nil {
			return err
		}
	}
	return nil
}

func (d *ShellDeleteDeployer) deleteStagingLogGroups(ctx context.Context) error {
	if d.projectID == "" {
		return nil
	}
	cwClient, err := d.newCloudWatchLogsClient()
	if err != nil {
		return err
	}
	for _, group := range []string{
		defaults.CloudWatchModelStagingLogGroup(d.projectID),
		defaults.CloudWatchImageBuildLogGroup(d.projectID),
	} {
		if err := deleteCloudWatchLogGroup(ctx, cwClient, group); err != nil {
			return err
		}
	}
	return nil
}

func (d *ShellDeleteDeployer) newCloudWatchLogsClient() (*cloudwatchlogs.Client, error) {
	if d.region == "" {
		return nil, fmt.Errorf("region is required for project shell delete")
	}
	return cloudwatchlogs.NewFromConfig(d.provider.config, func(opts *cloudwatchlogs.Options) {
		opts.Region = d.region
	}), nil
}

func (d *ShellDeleteDeployer) emptyStagingBucket(ctx context.Context) error {
	if d.bucketName == "" {
		return nil
	}
	s3Client, err := d.newS3Client()
	if err != nil {
		return err
	}
	return emptyProjectStagingBucket(ctx, s3Client, d.bucketName)
}

func (d *ShellDeleteDeployer) deleteStagingBucket(ctx context.Context) error {
	if d.bucketName == "" {
		return nil
	}
	s3Client, err := d.newS3Client()
	if err != nil {
		return err
	}
	if err := emptyProjectStagingBucket(ctx, s3Client, d.bucketName); err != nil {
		return err
	}
	_, err = s3Client.DeleteBucket(ctx, &s3.DeleteBucketInput{Bucket: awssdk.String(d.bucketName)})
	if err == nil {
		return nil
	}
	if awsapierr.HasCode(err, "NoSuchBucket") {
		return nil
	}
	if awsapierr.HasCode(err, "BucketNotEmpty") {
		return fmt.Errorf("failed to delete staging bucket %s: bucket is not empty; check for remaining object versions, delete markers, or concurrent writes: %w", d.bucketName, err)
	}
	return fmt.Errorf("failed to delete staging bucket %s: %w", d.bucketName, err)
}

func (d *ShellDeleteDeployer) stagingBucketExists(ctx context.Context) (bool, error) {
	if d.bucketName == "" {
		return false, nil
	}
	s3Client, err := d.newS3Client()
	if err != nil {
		return false, err
	}
	_, err = s3Client.HeadBucket(ctx, &s3.HeadBucketInput{Bucket: awssdk.String(d.bucketName)})
	if err != nil {
		if isS3BucketNotFound(err) {
			return false, nil
		}
		return false, err
	}
	return true, nil
}

func (d *ShellDeleteDeployer) stagingBucketEmpty(ctx context.Context) (bool, error) {
	if d.bucketName == "" {
		return true, nil
	}
	exists, err := d.stagingBucketExists(ctx)
	if err != nil {
		return false, err
	}
	if !exists {
		return true, nil
	}
	s3Client, err := d.newS3Client()
	if err != nil {
		return false, err
	}
	out, err := s3Client.ListObjectsV2(ctx, &s3.ListObjectsV2Input{
		Bucket:  awssdk.String(d.bucketName),
		MaxKeys: awssdk.Int32(1),
	})
	if err != nil {
		if isS3BucketNotFound(err) {
			return true, nil
		}
		return false, err
	}
	return len(out.Contents) == 0, nil
}

func isS3BucketNotFound(err error) bool {
	return awsapierr.HasCode(err, "NotFound") || awsapierr.HasCode(err, "NoSuchBucket")
}

func (d *ShellDeleteDeployer) newEC2Client() (*ec2.Client, error) {
	if d.region == "" {
		return nil, fmt.Errorf("region is required for project shell delete")
	}
	return ec2.NewFromConfig(d.provider.config, func(opts *ec2.Options) {
		opts.Region = d.region
	}), nil
}

func (d *ShellDeleteDeployer) newIAMClient() (*iam.Client, error) {
	if d.region == "" {
		return nil, fmt.Errorf("region is required for project shell delete")
	}
	return iam.NewFromConfig(d.provider.config), nil
}

func (d *ShellDeleteDeployer) newS3Client() (*s3.Client, error) {
	if d.region == "" {
		return nil, fmt.Errorf("region is required for project shell delete")
	}
	return s3.NewFromConfig(d.provider.config, func(opts *s3.Options) {
		opts.Region = d.region
	}), nil
}

func (d *ShellDeleteDeployer) emitStepEvent(_ context.Context, stepKey, stepName string, status state.Status, message, errMsg string) error {
	if d.stepObserver == nil {
		return nil
	}
	return d.stepObserver(deployment.StepEvent{
		Component: "project", ComponentID: d.projectID, Operation: "DELETE",
		StepKey:   stepKey,
		StepName:  stepName,
		Status:    status,
		Message:   message,
		Error:     errMsg,
		Timestamp: time.Now().UTC().Format(time.RFC3339),
	})
}

func collectWorkerSGIDs(awsState *state.ProviderAWS) []string {
	if awsState == nil {
		return nil
	}
	seen := make(map[string]struct{})
	var ids []string
	for _, infra := range []state.WorkerInfra{
		awsState.ModelWorkerInfra,
		awsState.ImageBuildWorkerInfra,
	} {
		sgID := strings.TrimSpace(infra.SGID)
		if sgID == "" {
			continue
		}
		if _, ok := seen[sgID]; ok {
			continue
		}
		seen[sgID] = struct{}{}
		ids = append(ids, sgID)
	}
	return ids
}

func collectWorkerIAMTargets(awsState *state.ProviderAWS) []workerIAMTarget {
	if awsState == nil {
		return nil
	}
	seen := make(map[string]struct{})
	var targets []workerIAMTarget
	for _, infra := range []state.WorkerInfra{
		awsState.ModelWorkerInfra,
		awsState.ImageBuildWorkerInfra,
	} {
		roleName := strings.TrimSpace(infra.IAMRoleName)
		if roleName == "" {
			continue
		}
		if _, ok := seen[roleName]; ok {
			continue
		}
		seen[roleName] = struct{}{}
		targets = append(targets, workerIAMTarget{
			roleName:    roleName,
			profileName: strings.TrimSpace(infra.InstanceProfileName),
		})
	}
	return targets
}

func clearProjectShellState(stateProj *state.Project) {
	if stateProj == nil || stateProj.Provider.AWS == nil {
		return
	}
	awsState := stateProj.Provider.AWS
	awsState.Storage = state.Storage{}
	awsState.TempEC2Workers = state.StagingWorkers{}
	awsState.ModelWorkerInfra = state.WorkerInfra{}
	awsState.ImageBuildWorkerInfra = state.WorkerInfra{}
}

func emptyProjectStagingBucket(ctx context.Context, s3Client artifacts.S3ListDeleteAPI, bucketName string) error {
	return artifacts.PaginatedDeleteObjects(ctx, s3Client, bucketName, "", artifacts.PaginatedDeleteOpts{
		NoSuchBucketOK: true,
		WrapListErr: func(err error) error {
			return fmt.Errorf("failed to list objects in bucket %s: %w", bucketName, err)
		},
		WrapDeleteErr: func(err error) error {
			return fmt.Errorf("failed to delete objects from bucket %s: %w", bucketName, err)
		},
	})
}
