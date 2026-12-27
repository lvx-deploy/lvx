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

package e2e

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"lvx-deploy/internal/deploy/providers/aws/workers/shared"
	"lvx-deploy/internal/repository"
	"lvx-deploy/internal/types/common"
	"lvx-deploy/internal/types/state"
)

// interruptWorkloadModelWorker is an explicitly planned failure injection.
// It only terminates the exact running worker named in project state after an
// independent account/region-scoped EC2 query confirms its ownership tags.
func interruptWorkloadModelWorker(ctx context.Context, runner liveProcessRunner, scope liveInventoryScope, expectedAccount string, project state.Project, modelID string) (string, error) {
	if runner == nil || project.ID != scope.ProjectID || project.Provider.AWS == nil || project.Provider.AWS.Region != scope.Region || !liveAWSAccountIDPattern.MatchString(expectedAccount) || project.Provider.AWS.AccountID != expectedAccount || scope.Profile == "" || validateLiveComponentID(common.ComponentKindModel, modelID) != nil {
		return "", fmt.Errorf("failure injection requires the approved project, account, region and model")
	}
	base, err := liveAWSInventoryBaseArgs(scope)
	if err != nil {
		return "", fmt.Errorf("failure injection requires a valid account scope")
	}
	queue := project.Provider.AWS.TempEC2Workers.ModelStaging
	if queue.Worker == nil || !workloadInstanceIDPattern.MatchString(queue.Worker.InstanceID) {
		return "", fmt.Errorf("failure injection requires an identified active model worker")
	}
	if _, ok := workloadRunningModelTask(queue, modelID); !ok {
		return "", fmt.Errorf("failure injection requires exactly one matching running model task")
	}
	identityArgs := append([]string{"sts", "get-caller-identity", "--query", "Account", "--output", "json"}, base...)
	identityOutput, err := runner.Run(ctx, "aws", identityArgs...)
	var account string
	if err != nil || json.Unmarshal(identityOutput, &account) != nil || account != expectedAccount {
		return "", fmt.Errorf("failure injection AWS account was not confirmed")
	}
	id := queue.Worker.InstanceID
	args := []string{"ec2", "describe-instances", "--instance-ids", id, "--filters", "Name=tag:lvx-deploy:managed,Values=true", "Name=tag:lvx-deploy:project_id,Values=" + scope.ProjectID, "Name=tag:lvx-deploy:component,Values=project", "Name=tag:lvx-deploy:lifecycle,Values=ephemeral", "Name=instance-state-name,Values=running", "--query", "Reservations[].Instances[].InstanceId", "--output", "json"}
	args = append(args, base...)
	output, err := runner.Run(ctx, "aws", args...)
	if err != nil {
		return "", fmt.Errorf("could not verify model worker ownership")
	}
	var ids []string
	if json.Unmarshal(output, &ids) != nil || len(ids) != 1 || ids[0] != id {
		return "", fmt.Errorf("model worker ownership or running state was not confirmed")
	}
	args = append([]string{"ec2", "terminate-instances", "--instance-ids", id, "--output", "json"}, base...)
	output, err = runner.Run(ctx, "aws", args...)
	if err != nil {
		return "", fmt.Errorf("could not interrupt the approved model worker")
	}
	var result struct {
		Instances []struct {
			InstanceID string `json:"InstanceId"`
			State      struct {
				Name string `json:"Name"`
			} `json:"CurrentState"`
		} `json:"TerminatingInstances"`
	}
	if json.Unmarshal(output, &result) != nil || len(result.Instances) != 1 || result.Instances[0].InstanceID != id || (result.Instances[0].State.Name != "shutting-down" && result.Instances[0].State.Name != "terminated") {
		return "", fmt.Errorf("model worker interruption was not confirmed")
	}
	return id, nil
}

// runWorkloadModelFailureRetry uses a pinned disposable CPU-staging fixture.
// It must run after non-disruptive checks with project cleanup already armed.
// Both callbacks must verify remaining budget and Standard On-Demand quota.
// beforeLaunch runs both before and after planning the fixture, so the second
// call can include its pending staging demand in strict preflight.
func runWorkloadModelFailureRetry(ctx context.Context, h *TestHelper, repo *repository.ProjectRepository, runner liveProcessRunner, scope liveInventoryScope, account string, beforeLaunch, beforeRetry func(context.Context) error) error {
	if beforeLaunch == nil || beforeRetry == nil {
		return fmt.Errorf("failure injection requires budget and CPU quota checks")
	}
	if err := beforeLaunch(ctx); err != nil {
		return fmt.Errorf("failure fixture launch blocked by budget or quota")
	}
	const ref = "Qwen/Qwen2.5-7B-Instruct:a09a35458c702b33eeacc393d103063234e8bc28"
	added := h.RunLiveContext(ctx, "model", "add", ref, "--name", "failure-retry-fixture", "--yes")
	modelID := h.ExtractIDWithPrefix(added.Output, "mdl")
	if added.ExitCode != 0 || validateLiveComponentID(common.ComponentKindModel, modelID) != nil {
		return fmt.Errorf("could not plan the pinned failure fixture")
	}
	if err := beforeLaunch(ctx); err != nil {
		return fmt.Errorf("failure fixture launch blocked by budget or quota")
	}
	first := h.RunLiveContextDetachAfter(ctx, []string{"Staging Models"}, "deploy", "--yes")
	if first.ExitCode != 0 || !strings.Contains(first.Output, "resume in-flight deployment watch") || strings.Contains(first.Output, "Model staging complete") {
		return fmt.Errorf("failure fixture did not detach during staging")
	}
	project, worker, taskID, err := waitForWorkloadModelTask(ctx, h, repo, modelID, "")
	if err != nil {
		return err
	}
	if _, err := interruptWorkloadModelWorker(ctx, runner, scope, account, project, modelID); err != nil {
		return err
	}
	failed := h.RunLiveContextAttached(ctx, "deploy", "--yes", "--wait-services")
	if failed.ExitCode == 0 || !strings.Contains(failed.Output, shared.DeadWorkerRunningTaskMessage) || strings.Contains(failed.Output, "Model staging complete") {
		return fmt.Errorf("interrupted worker did not produce the expected failed deployment")
	}
	failedState, err := repo.ReadState()
	if err != nil || validateWorkloadWorkerFailure(failedState, modelID, taskID) != nil {
		return fmt.Errorf("interrupted task did not preserve retryable failure evidence")
	}
	if err := waitForWorkloadWorkerTermination(ctx, runner, scope, worker, 5*time.Second); err != nil {
		return err
	}
	if err := beforeRetry(ctx); err != nil {
		return fmt.Errorf("failure fixture retry blocked by budget or quota")
	}
	retry := h.RunLiveContextDetachAfter(ctx, []string{"Staging Models"}, "deploy", "--yes")
	if retry.ExitCode != 0 || !strings.Contains(retry.Output, "resume in-flight deployment watch") {
		return fmt.Errorf("retry did not detach during staging")
	}
	_, retryWorker, _, err := waitForWorkloadModelTask(ctx, h, repo, modelID, worker)
	if err != nil {
		return err
	}
	settled := h.RunLiveContextAttached(ctx, "deploy", "--yes", "--wait-services")
	if settled.ExitCode != 0 {
		return fmt.Errorf("model staging retry did not complete")
	}
	ready, err := repo.ReadState()
	if err != nil || validateWorkloadModelRetry(ready, modelID) != nil {
		return fmt.Errorf("model staging retry did not reach READY")
	}
	if err := waitForWorkloadWorkerTermination(ctx, runner, scope, retryWorker, 5*time.Second); err != nil {
		return err
	}
	return nil
}

func waitForWorkloadModelTask(ctx context.Context, h *TestHelper, repo *repository.ProjectRepository, modelID, oldWorker string) (state.Project, string, string, error) {
	for {
		staging := h.RunLiveContext(ctx, "staging")
		if staging.ExitCode != 0 {
			return state.Project{}, "", "", fmt.Errorf("could not reconcile model staging")
		}
		project, err := repo.ReadState()
		if err != nil || project.Provider.AWS == nil {
			return state.Project{}, "", "", fmt.Errorf("could not read model staging state")
		}
		if err := rejectSettledWorkloadFixture(project, modelID); err != nil {
			return state.Project{}, "", "", err
		}
		queue := project.Provider.AWS.TempEC2Workers.ModelStaging
		if queue.Worker != nil && workloadInstanceIDPattern.MatchString(queue.Worker.InstanceID) && queue.Worker.InstanceID != oldWorker {
			if taskID, ok := workloadRunningModelTask(queue, modelID); ok {
				return project, queue.Worker.InstanceID, taskID, nil
			}
		}
		select {
		case <-ctx.Done():
			return state.Project{}, "", "", fmt.Errorf("model staging task did not reach RUNNING before the deadline")
		case <-time.After(5 * time.Second):
		}
	}
}

// The model worker marks its claimed queue task RUNNING but does not populate
// CurrentTaskID. Require exactly one running task across the single-worker
// queue and honor CurrentTaskID if a future worker provides it.
func workloadRunningModelTask(queue common.StagingQueue, modelID string) (string, bool) {
	if queue.Worker == nil {
		return "", false
	}
	var id string
	for _, task := range queue.Tasks {
		if task.Status != common.StagingTaskStatusRunning {
			continue
		}
		if id != "" || task.ModelID != modelID || task.ID == "" {
			return "", false
		}
		id = task.ID
	}
	if id == "" || (queue.Worker.CurrentTaskID != "" && queue.Worker.CurrentTaskID != id) {
		return "", false
	}
	return id, true
}

// A fast fixture can finish before the polling loop sees its running task.
// Do not keep a GPU service running until the overall deadline in that case.
func rejectSettledWorkloadFixture(project state.Project, modelID string) error {
	for _, model := range project.Models {
		if model.ID == modelID && model.Status == state.ModelStatusReady {
			return fmt.Errorf("model staging settled before its running worker could be captured")
		}
	}
	return nil
}

func validateWorkloadWorkerFailure(project state.Project, modelID, taskID string) error {
	if project.Provider.AWS == nil {
		return fmt.Errorf("failure state is missing AWS worker data")
	}
	queue := project.Provider.AWS.TempEC2Workers.ModelStaging
	if queue.Worker != nil {
		return fmt.Errorf("failed worker was not cleared")
	}
	for _, task := range queue.Tasks {
		if task.ID == taskID && task.ModelID == modelID && task.Status == common.StagingTaskStatusFailed && task.Error != nil && task.Error.Retryable && task.Error.Message == shared.DeadWorkerRunningTaskMessage {
			return nil
		}
	}
	// Reconciliation keeps terminal failure details on the model while trimming
	// terminal tasks from the state queue.
	for _, model := range project.Models {
		if model.ID == modelID && model.Status == state.ModelStatusError && model.Staging.TaskID == taskID && model.Staging.Error != nil && model.Staging.Error.Retryable && model.Staging.Error.Message == shared.DeadWorkerRunningTaskMessage {
			return nil
		}
	}
	return fmt.Errorf("interrupted task did not record the expected retryable worker failure")
}

func validateWorkloadModelRetry(project state.Project, modelID string) error {
	for _, model := range project.Models {
		if model.ID == modelID && model.Status == state.ModelStatusReady && model.Staging.Status == common.StagingTaskStatusSucceeded {
			return nil
		}
	}
	return fmt.Errorf("model retry did not reach READY and SUCCEEDED")
}
