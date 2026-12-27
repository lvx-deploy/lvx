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
	"encoding/json"
	"fmt"
	"io"
	"lvx-deploy/internal/deploy/providers/aws/workers/shared"
	"strings"
	"time"

	"lvx-deploy/internal/awsapierr"
	"lvx-deploy/internal/defaults"
	"lvx-deploy/internal/types/common"

	awssdk "github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/ec2"
	"github.com/aws/aws-sdk-go-v2/service/s3"
)

const (
	workerFirstHeartbeatGrace     = 3 * time.Minute
	workerUnresponsiveAfterLaunch = 10 * time.Minute
)

type workerHeartbeatPayload struct {
	WorkerID  string `json:"worker_id"`
	UpdatedAt string `json:"updated_at"`
	Phase     string `json:"phase"`
	Message   string `json:"message"`
}

// readWorkerHeartbeat reads the worker liveness object from S3.
// Returns (nil, nil) when the object does not exist.
func readWorkerHeartbeat(ctx context.Context, client shared.S3API, bucket, key string) (*workerHeartbeatPayload, *time.Time, error) {
	if bucket == "" || key == "" {
		return nil, nil, nil
	}
	out, err := client.GetObject(ctx, &s3.GetObjectInput{
		Bucket: awssdk.String(bucket),
		Key:    awssdk.String(key),
	})
	if err != nil {
		if awsapierr.HasCode(err, "NoSuchKey") || awsapierr.HasCode(err, "NotFound") {
			return nil, nil, nil
		}
		return nil, nil, fmt.Errorf("failed to read worker heartbeat at %s: %w", key, err)
	}
	defer out.Body.Close()

	body, err := io.ReadAll(out.Body)
	if err != nil {
		return nil, nil, fmt.Errorf("failed to read worker heartbeat body: %w", err)
	}

	var payload workerHeartbeatPayload
	if err := json.Unmarshal(body, &payload); err != nil {
		return nil, nil, fmt.Errorf("failed to decode worker heartbeat JSON: %w", err)
	}

	var ts *time.Time
	if out.LastModified != nil {
		t := out.LastModified.UTC()
		ts = &t
	}
	if payload.UpdatedAt != "" {
		if parsed, err := time.Parse(time.RFC3339, payload.UpdatedAt); err == nil {
			t := parsed.UTC()
			ts = &t
		}
	}
	return &payload, ts, nil
}

func applyWorkerHeartbeat(worker *common.StagingWorkerSnapshot, payload *workerHeartbeatPayload, ts *time.Time) {
	if worker == nil {
		return
	}
	if ts != nil {
		worker.LastHeartbeatAt = ts
	}
	if payload == nil {
		return
	}
	if phase := strings.TrimSpace(payload.Phase); phase != "" {
		worker.Phase = common.StagingPhase(phase)
	}
	if msg := strings.TrimSpace(payload.Message); msg != "" {
		worker.BootMessage = msg
	}
}

func isWorkerUnresponsive(now, launchedAt, lastHeartbeat time.Time) bool {
	if launchedAt.IsZero() {
		return false
	}
	age := now.Sub(launchedAt)
	if age < workerFirstHeartbeatGrace {
		return false
	}
	if !lastHeartbeat.IsZero() && now.Sub(lastHeartbeat) <= workerHeartbeatStaleAfter {
		return false
	}
	return age >= workerUnresponsiveAfterLaunch
}

// workerLaunchGraceActive prevents an immediately launched EC2 worker from
// being declared dead while DescribeInstances is still eventually consistent
// and before the worker has had time to publish its first heartbeat.
func workerLaunchGraceActive(now time.Time, worker *common.StagingWorkerSnapshot) bool {
	if worker == nil || worker.LaunchedAt == nil {
		return false
	}
	launchedAt := worker.LaunchedAt.UTC()
	if now.Before(launchedAt) {
		return true
	}
	return now.Sub(launchedAt) < workerFirstHeartbeatGrace
}

func (p *Provider) terminateWorkerInstance(ctx context.Context, region, instanceID string) error {
	if instanceID == "" {
		return nil
	}
	ec2Client := ec2.NewFromConfig(p.config, func(opts *ec2.Options) {
		opts.Region = region
	})
	_, err := ec2Client.TerminateInstances(ctx, &ec2.TerminateInstancesInput{
		InstanceIds: []string{instanceID},
	})
	if err != nil {
		return fmt.Errorf("TerminateInstances failed for %s: %w", instanceID, err)
	}
	return nil
}

// reconcileUnresponsiveImageBuildWorkerForImage terminates a silent per-image build
// worker and marks the task failed when the instance is unresponsive.
func (p *Provider) reconcileUnresponsiveImageBuildWorkerForImage(
	ctx context.Context,
	s3Client shared.S3API,
	bucket, region, imageID string,
	worker *common.StagingWorkerSnapshot,
	task *common.StagingTask,
	now time.Time,
) (bool, error) {
	if worker == nil || worker.InstanceID == "" || task == nil {
		return false, nil
	}
	if task.Status != common.StagingTaskStatusRunning && task.Status != common.StagingTaskStatusQueued {
		return false, nil
	}

	heartbeatKey := defaults.ImageBuildWorkerHeartbeatKey(imageID)
	payload, heartbeatAt, err := readWorkerHeartbeat(ctx, s3Client, bucket, heartbeatKey)
	if err != nil {
		return false, err
	}
	applyWorkerHeartbeat(worker, payload, heartbeatAt)

	var lastHeartbeat time.Time
	if heartbeatAt != nil {
		lastHeartbeat = *heartbeatAt
	}
	launchedAt := time.Time{}
	if worker.LaunchedAt != nil {
		launchedAt = worker.LaunchedAt.UTC()
	}
	if !isWorkerUnresponsive(now, launchedAt, lastHeartbeat) {
		return false, nil
	}

	instanceID := worker.InstanceID
	if err := p.terminateWorkerInstance(ctx, region, instanceID); err != nil {
		return false, err
	}

	if task.Status == common.StagingTaskStatusRunning {
		task.Status = common.StagingTaskStatusFailed
		task.Error = &common.StagingError{
			Message:   "worker unresponsive: no recent heartbeat; instance terminated",
			Retryable: true,
		}
		task.UpdatedAt = &now
	}
	return true, nil
}
