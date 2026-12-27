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
	"errors"
	"strings"
	"testing"

	"lvx-deploy/internal/deploy/providers/aws/workers/shared"
	"lvx-deploy/internal/types/common"
	"lvx-deploy/internal/types/state"
)

func TestInterruptWorkloadModelWorkerRequiresAccountAndOwnership(t *testing.T) {
	const id = "i-0123456789abcdef0"
	project := state.Project{ID: "prj-test1234", Provider: state.ProjectProvider{AWS: &state.ProviderAWS{AccountID: "123456789012", Region: "us-west-2", TempEC2Workers: state.StagingWorkers{ModelStaging: common.StagingQueue{Worker: &common.StagingWorkerSnapshot{InstanceID: id, CurrentTaskID: "tsk-test1234"}, Tasks: []common.StagingTask{{ID: "tsk-test1234", ModelID: "mdl-test1234", Status: common.StagingTaskStatusRunning}}}}}}}
	scope := liveInventoryScope{ProjectID: project.ID, Region: "us-west-2", Profile: "qualification-test"}
	for _, tc := range []struct {
		name, account, ids string
		shouldTerminate    bool
	}{
		{"owned", `"123456789012"`, `["` + id + `"]`, true},
		{"wrong account", `"999999999999"`, `["` + id + `"]`, false},
		{"missing ownership", `"123456789012"`, `[]`, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			terminated := false
			runner := livePreflightProcessFunc(func(_ context.Context, _ string, args ...string) ([]byte, error) {
				switch {
				case args[0] == "sts":
					return []byte(tc.account), nil
				case args[1] == "describe-instances":
					return []byte(tc.ids), nil
				case args[1] == "terminate-instances":
					terminated = true
					return []byte(`{"TerminatingInstances":[{"InstanceId":"` + id + `","CurrentState":{"Name":"shutting-down"}}]}`), nil
				default:
					t.Fatalf("unexpected call %s", strings.Join(args, " "))
					return nil, nil
				}
			})
			_, err := interruptWorkloadModelWorker(context.Background(), runner, scope, "123456789012", project, "mdl-test1234")
			if terminated != tc.shouldTerminate || (err == nil) != tc.shouldTerminate {
				t.Fatalf("terminated=%t err=%v", terminated, err)
			}
		})
	}
}

func TestWorkloadFailureFixtureRequiresBudgetAndQuotaBeforeMutation(t *testing.T) {
	blocked := func(context.Context) error { return errors.New("blocked") }
	if err := runWorkloadModelFailureRetry(context.Background(), nil, nil, nil, liveInventoryScope{}, "", blocked, blocked); err == nil {
		t.Fatal("failed budget check must block all mutation")
	}
	if err := runWorkloadModelFailureRetry(context.Background(), nil, nil, nil, liveInventoryScope{}, "", nil, blocked); err == nil {
		t.Fatal("missing launch guard must block all mutation")
	}
}

func TestWorkloadRunningModelTaskUsesQueueClaim(t *testing.T) {
	queue := common.StagingQueue{Worker: &common.StagingWorkerSnapshot{InstanceID: "i-0123456789abcdef0"}, Tasks: []common.StagingTask{{ID: "tsk-test1234", ModelID: "mdl-test1234", Status: common.StagingTaskStatusRunning}}}
	if id, ok := workloadRunningModelTask(queue, "mdl-test1234"); !ok || id != "tsk-test1234" {
		t.Fatal("a single claimed running task must be recognized without CurrentTaskID")
	}
	queue.Worker.CurrentTaskID = "tsk-other123"
	if _, ok := workloadRunningModelTask(queue, "mdl-test1234"); ok {
		t.Fatal("conflicting explicit worker task must be rejected")
	}
	queue.Worker.CurrentTaskID = ""
	queue.Tasks = append(queue.Tasks, common.StagingTask{ID: "tsk-other123", ModelID: "mdl-other123", Status: common.StagingTaskStatusRunning})
	if _, ok := workloadRunningModelTask(queue, "mdl-test1234"); ok {
		t.Fatal("multiple running tasks must be rejected")
	}
}

func TestInterruptWorkloadModelWorkerWithoutCurrentTaskID(t *testing.T) {
	const instanceID = "i-0123456789abcdef0"
	project := state.Project{ID: "prj-test1234", Provider: state.ProjectProvider{AWS: &state.ProviderAWS{AccountID: "123456789012", Region: "us-west-2", TempEC2Workers: state.StagingWorkers{ModelStaging: common.StagingQueue{Worker: &common.StagingWorkerSnapshot{InstanceID: instanceID}, Tasks: []common.StagingTask{{ID: "tsk-test1234", ModelID: "mdl-test1234", Status: common.StagingTaskStatusRunning}}}}}}}
	runner := livePreflightProcessFunc(func(_ context.Context, _ string, args ...string) ([]byte, error) {
		switch {
		case args[0] == "sts":
			return []byte(`"123456789012"`), nil
		case args[1] == "describe-instances":
			return []byte(`["` + instanceID + `"]`), nil
		case args[1] == "terminate-instances":
			return []byte(`{"TerminatingInstances":[{"InstanceId":"` + instanceID + `","CurrentState":{"Name":"shutting-down"}}]}`), nil
		default:
			t.Fatalf("unexpected call %s", strings.Join(args, " "))
			return nil, nil
		}
	})
	scope := liveInventoryScope{ProjectID: project.ID, Region: "us-west-2", Profile: "qualification-test"}
	if id, err := interruptWorkloadModelWorker(context.Background(), runner, scope, "123456789012", project, "mdl-test1234"); err != nil || id != instanceID {
		t.Fatalf("owned running worker was not selected: %s %v", id, err)
	}
}

func TestWorkloadFailureAndRetryRequireRealStateTransitions(t *testing.T) {
	modelID, taskID := "mdl-test1234", "tsk-test1234"
	project := state.Project{Provider: state.ProjectProvider{AWS: &state.ProviderAWS{TempEC2Workers: state.StagingWorkers{ModelStaging: common.StagingQueue{Tasks: []common.StagingTask{{ID: taskID, ModelID: modelID, Status: common.StagingTaskStatusFailed, Error: &common.StagingError{Message: shared.DeadWorkerRunningTaskMessage, Retryable: true}}}}}}}}
	if err := validateWorkloadWorkerFailure(project, modelID, taskID); err != nil {
		t.Fatal(err)
	}
	project.Provider.AWS.TempEC2Workers.ModelStaging.Tasks = nil
	project.Models = []state.Model{{Component: state.Component{ID: modelID}, Status: state.ModelStatusError, Staging: state.ModelStaging{TaskID: taskID, Error: &common.StagingError{Message: shared.DeadWorkerRunningTaskMessage, Retryable: true}}}}
	if err := validateWorkloadWorkerFailure(project, modelID, taskID); err != nil {
		t.Fatalf("compacted model failure should retain its task evidence: %v", err)
	}
	project.Models[0].Staging.TaskID = "tsk-other123"
	if validateWorkloadWorkerFailure(project, modelID, taskID) == nil {
		t.Fatal("a failure from a different task must not qualify")
	}
	project.Models = nil
	if validateWorkloadModelRetry(project, modelID) == nil {
		t.Fatal("retry cannot pass without a ready model")
	}
	project.Models = []state.Model{{Component: state.Component{ID: modelID}, Status: state.ModelStatusReady, Staging: state.ModelStaging{Status: common.StagingTaskStatusSucceeded}}}
	if err := validateWorkloadModelRetry(project, modelID); err != nil {
		t.Fatal(err)
	}
	project.Provider.AWS.TempEC2Workers.ModelStaging.Worker = &common.StagingWorkerSnapshot{InstanceID: "i-0123456789abcdef0"}
	if validateWorkloadWorkerFailure(project, modelID, taskID) == nil {
		t.Fatal("uncleared worker must not pass")
	}
}

func TestWorkloadFixtureDoesNotWaitAfterSettling(t *testing.T) {
	project := state.Project{Models: []state.Model{{Component: state.Component{ID: "mdl-test1234"}, Status: state.ModelStatusStaging}}}
	if err := rejectSettledWorkloadFixture(project, "mdl-test1234"); err != nil {
		t.Fatal(err)
	}
	project.Models[0].Status = state.ModelStatusReady
	if rejectSettledWorkloadFixture(project, "mdl-test1234") == nil {
		t.Fatal("ready fixture must stop worker polling")
	}
	project.Models[0].Status = state.ModelStatusError
	if err := rejectSettledWorkloadFixture(project, "mdl-test1234"); err != nil {
		t.Fatal("a prior failure can remain in state while a retry starts")
	}
}
