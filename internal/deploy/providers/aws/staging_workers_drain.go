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
	"lvx-deploy/internal/deploy/providers/aws/workers/imagebuild"
	"lvx-deploy/internal/deploy/providers/aws/workers/shared"
	"strings"
	"time"

	"lvx-deploy/internal/awsapierr"
	"lvx-deploy/internal/defaults"
	awstags "lvx-deploy/internal/deploy/providers/aws/tags"
	"lvx-deploy/internal/types/common"
	"lvx-deploy/internal/types/state"

	awssdk "github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/ec2"
	ec2types "github.com/aws/aws-sdk-go-v2/service/ec2/types"
	"github.com/aws/aws-sdk-go-v2/service/s3"
)

const (
	stagingDrainCancelMessage   = "staging stopped for network delete"
	stagingWorkerDrainTimeout   = 10 * time.Minute
	stagingWorkerDrainPollEvery = 5 * time.Second
)

// DrainStagingWorkers terminates ephemeral staging/build EC2 workers and cancels
// in-flight queue work so network teardown can proceed.
func (p *Provider) DrainStagingWorkers(ctx context.Context, stateProj *state.Project) error {
	if stateProj == nil || stateProj.Provider.AWS == nil {
		return nil
	}
	awsState := stateProj.Provider.AWS
	region := strings.TrimSpace(awsState.Region)
	if region == "" {
		region = p.Region()
	}
	if region == "" {
		return fmt.Errorf("aws region is required to drain staging workers")
	}

	instanceIDs := collectStagingWorkerInstanceIDs(awsState, stateProj.Images)
	projectID := strings.TrimSpace(stateProj.ID)
	discoveredIDs, err := discoverActiveProjectWorkerInstanceIDs(
		ctx,
		ec2.NewFromConfig(p.config, func(opts *ec2.Options) { opts.Region = region }),
		projectID,
	)
	if err != nil {
		return fmt.Errorf("failed to discover active project workers before network teardown: %w", err)
	}
	for _, instanceID := range discoveredIDs {
		instanceIDs = appendUniqueInstanceID(instanceIDs, instanceID)
	}
	bucket := strings.TrimSpace(awsState.Storage.BucketName)

	var s3Client shared.S3QueueAPI
	if bucket != "" {
		if p.modelQueueS3ClientFn != nil {
			s3Client = p.modelQueueS3ClientFn(region)
		} else {
			s3Client = s3.NewFromConfig(p.config, func(opts *s3.Options) {
				opts.Region = region
			})
		}
		queueKeys := []string{
			defaults.S3KeyModelStagingQueue,
		}
		for _, key := range queueKeys {
			queue, _, err := shared.ReadQueue(ctx, s3Client, bucket, key)
			if err != nil {
				return fmt.Errorf("failed to read staging queue %s: %w", key, err)
			}
			if queue != nil && queue.Worker != nil {
				instanceIDs = appendUniqueInstanceID(instanceIDs, queue.Worker.InstanceID)
			}
		}
	}

	if len(instanceIDs) > 0 {
		if err := p.terminateStagingWorkerInstances(ctx, region, instanceIDs); err != nil {
			return err
		}
		if err := p.waitForStagingWorkerInstancesTerminated(ctx, region, instanceIDs, stagingWorkerDrainTimeout); err != nil {
			return err
		}
	}

	now := time.Now().UTC()
	if bucket != "" && s3Client != nil {
		targets := []struct {
			key string
		}{
			{key: defaults.S3KeyModelStagingQueue},
		}
		for _, target := range targets {
			queue, etag, err := shared.ReadQueue(ctx, s3Client, bucket, target.key)
			if err != nil {
				return fmt.Errorf("failed to read staging queue %s: %w", target.key, err)
			}
			if queue == nil {
				continue
			}
			if !cancelQueueForNetworkDelete(queue, now) {
				continue
			}
			normalizeStagingQueue(queue)
			if _, err := shared.WriteQueue(ctx, s3Client, bucket, target.key, queue, etag); err != nil {
				return fmt.Errorf("failed to update staging queue %s: %w", target.key, err)
			}
		}
		if err := cancelImageBuildTasksForNetworkDelete(ctx, s3Client, bucket, stateProj.Images, now); err != nil {
			return err
		}
	}

	vpcID := projectVPCIDFromState(stateProj)
	if vpcID != "" && projectID != "" {
		if err := p.deleteProjectSecurityGroupsInVPC(ctx, region, vpcID, projectID, collectWorkerSGIDs(awsState)); err != nil {
			return fmt.Errorf("failed to delete project worker security groups before network teardown: %w", err)
		}
	}

	clearStagingWorkersState(awsState)
	clearImageBuildWorkersState(stateProj.Images)
	markIdleImageBuildsCancelled(stateProj, now)
	return nil
}

type ec2DescribeWorkerInstancesAPI interface {
	DescribeInstances(context.Context, *ec2.DescribeInstancesInput, ...func(*ec2.Options)) (*ec2.DescribeInstancesOutput, error)
}

func discoverActiveProjectWorkerInstanceIDs(
	ctx context.Context,
	client ec2DescribeWorkerInstancesAPI,
	projectID string,
) ([]string, error) {
	projectID = strings.TrimSpace(projectID)
	if projectID == "" {
		return nil, nil
	}
	out, err := client.DescribeInstances(ctx, &ec2.DescribeInstancesInput{
		Filters: []ec2types.Filter{
			{Name: awssdk.String(awstags.TagFilterName("project_id")), Values: []string{projectID}},
			{Name: awssdk.String(awstags.TagFilterName("lifecycle")), Values: []string{"ephemeral"}},
			{Name: awssdk.String("instance-state-name"), Values: []string{
				string(ec2types.InstanceStateNamePending),
				string(ec2types.InstanceStateNameRunning),
				string(ec2types.InstanceStateNameShuttingDown),
				string(ec2types.InstanceStateNameStopping),
				string(ec2types.InstanceStateNameStopped),
			}},
		},
	})
	if err != nil {
		return nil, err
	}
	var ids []string
	for _, reservation := range out.Reservations {
		for _, instance := range reservation.Instances {
			ids = appendUniqueInstanceID(ids, awssdk.ToString(instance.InstanceId))
		}
	}
	return ids, nil
}

func collectStagingWorkerInstanceIDs(awsState *state.ProviderAWS, images []state.Image) []string {
	var ids []string
	for _, queue := range []common.StagingQueue{
		awsState.TempEC2Workers.ModelStaging,
	} {
		if queue.Worker != nil {
			ids = appendUniqueInstanceID(ids, queue.Worker.InstanceID)
		}
	}
	for _, si := range images {
		if si.Build.Worker != nil {
			ids = appendUniqueInstanceID(ids, si.Build.Worker.InstanceID)
		}
	}
	return ids
}

func cancelImageBuildTasksForNetworkDelete(
	ctx context.Context,
	client shared.S3QueueAPI,
	bucket string,
	images []state.Image,
	now time.Time,
) error {
	for i := range images {
		si := &images[i]
		if !state.ImageBuildActive(*si) {
			continue
		}
		task, err := imagebuild.ReadBuildTask(ctx, client, bucket, si.ID)
		if err != nil {
			return fmt.Errorf("failed to read build task for %s: %w", si.ID, err)
		}
		if task == nil {
			continue
		}
		imagebuild.SyncImageBuildDestination(si, task.Destination.AMI)
		switch task.Status {
		case common.StagingTaskStatusQueued, common.StagingTaskStatusRunning:
		default:
			continue
		}
		markStagingTaskCancelled(task, stagingDrainCancelMessage, now)
		if err := imagebuild.WriteBuildTask(ctx, client, bucket, si.ID, task); err != nil {
			return fmt.Errorf("failed to cancel build task for %s: %w", si.ID, err)
		}
	}
	return nil
}

func clearImageBuildWorkersState(images []state.Image) {
	for i := range images {
		images[i].Build.Worker = nil
	}
}

func appendUniqueInstanceID(ids []string, instanceID string) []string {
	instanceID = strings.TrimSpace(instanceID)
	if instanceID == "" {
		return ids
	}
	for _, existing := range ids {
		if existing == instanceID {
			return ids
		}
	}
	return append(ids, instanceID)
}

func cancelQueueForNetworkDelete(queue *common.StagingQueue, now time.Time) bool {
	if queue == nil {
		return false
	}
	changed := cancelAllNonTerminalQueueTasks(queue, stagingDrainCancelMessage, now)
	if queue.Worker != nil {
		queue.Worker = nil
		changed = true
	}
	return changed
}

func clearStagingWorkersState(awsState *state.ProviderAWS) {
	awsState.TempEC2Workers = state.StagingWorkers{}
	clearWorkerInfraSecurityGroup(&awsState.ModelWorkerInfra)
	clearWorkerInfraSecurityGroup(&awsState.ImageBuildWorkerInfra)
}

func clearWorkerInfraSecurityGroup(infra *state.WorkerInfra) {
	if infra == nil {
		return
	}
	infra.SGID = ""
}

func (p *Provider) terminateStagingWorkerInstances(ctx context.Context, region string, instanceIDs []string) error {
	if len(instanceIDs) == 0 {
		return nil
	}
	if p.terminateStagingWorkersFn != nil {
		return p.terminateStagingWorkersFn(ctx, region, instanceIDs)
	}
	ec2Client := ec2.NewFromConfig(p.config, func(opts *ec2.Options) {
		opts.Region = region
	})
	_, err := ec2Client.TerminateInstances(ctx, &ec2.TerminateInstancesInput{
		InstanceIds: instanceIDs,
	})
	if err != nil {
		return fmt.Errorf("failed to terminate staging workers: %w", err)
	}
	return nil
}

func (p *Provider) waitForStagingWorkerInstancesTerminated(ctx context.Context, region string, instanceIDs []string, timeout time.Duration) error {
	if len(instanceIDs) == 0 {
		return nil
	}

	deadline := time.Now().Add(timeout)
	ec2Client := ec2.NewFromConfig(p.config, func(opts *ec2.Options) {
		opts.Region = region
	})

	for {
		done, err := stagingWorkerInstancesDrained(ctx, ec2Client, instanceIDs)
		if err != nil {
			return err
		}
		if done {
			return nil
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("timed out after %s waiting for staging workers to terminate", timeout)
		}

		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(stagingWorkerDrainPollEvery):
		}
	}
}

func stagingWorkerInstancesDrained(ctx context.Context, ec2Client *ec2.Client, instanceIDs []string) (bool, error) {
	out, err := ec2Client.DescribeInstances(ctx, &ec2.DescribeInstancesInput{
		InstanceIds: instanceIDs,
	})
	if err != nil {
		if awsapierr.HasCode(err, "InvalidInstanceID.NotFound") {
			return true, nil
		}
		return false, fmt.Errorf("DescribeInstances failed while draining staging workers: %w", err)
	}

	pending := make(map[string]struct{}, len(instanceIDs))
	for _, id := range instanceIDs {
		pending[id] = struct{}{}
	}

	for _, reservation := range out.Reservations {
		for _, inst := range reservation.Instances {
			id := awssdk.ToString(inst.InstanceId)
			delete(pending, id)
			if inst.State == nil {
				continue
			}
			switch inst.State.Name {
			case ec2types.InstanceStateNamePending,
				ec2types.InstanceStateNameRunning,
				ec2types.InstanceStateNameShuttingDown,
				ec2types.InstanceStateNameStopping:
				return false, nil
			default:
			}
		}
	}

	return len(pending) == 0, nil
}
