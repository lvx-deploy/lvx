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
	"testing"
	"time"

	"lvx-deploy/internal/types/common"
	"lvx-deploy/internal/types/state"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/ec2"
	ec2types "github.com/aws/aws-sdk-go-v2/service/ec2/types"
)

func TestCancelQueueForNetworkDelete(t *testing.T) {
	now := time.Date(2026, 7, 12, 21, 0, 0, 0, time.UTC)
	queue := &common.StagingQueue{
		Worker: &common.StagingWorkerSnapshot{InstanceID: "i-123"},
		Tasks: []common.StagingTask{
			{ID: "tsk-1", Status: common.StagingTaskStatusQueued},
			{ID: "tsk-2", Status: common.StagingTaskStatusRunning},
			{ID: "tsk-3", Status: common.StagingTaskStatusSucceeded},
		},
	}

	if !cancelQueueForNetworkDelete(queue, now) {
		t.Fatal("expected queue mutation")
	}
	if queue.Worker != nil {
		t.Fatal("expected worker cleared")
	}
	if queue.Tasks[0].Status != common.StagingTaskStatusCancelled {
		t.Fatalf("queued task status = %q", queue.Tasks[0].Status)
	}
	if queue.Tasks[1].Status != common.StagingTaskStatusCancelled {
		t.Fatalf("running task status = %q", queue.Tasks[1].Status)
	}
	if queue.Tasks[2].Status != common.StagingTaskStatusSucceeded {
		t.Fatalf("succeeded task status = %q", queue.Tasks[2].Status)
	}
}

func TestCollectStagingWorkerInstanceIDs(t *testing.T) {
	ids := collectStagingWorkerInstanceIDs(&state.ProviderAWS{
		TempEC2Workers: state.StagingWorkers{
			ModelStaging: common.StagingQueue{
				Worker: &common.StagingWorkerSnapshot{InstanceID: "i-model"},
			},
		},
	}, []state.Image{{
		Component: state.ComponentID("img-a"),
		Build: state.ImageBuild{
			Worker: &common.StagingWorkerSnapshot{InstanceID: "i-build"},
		},
	}})
	if len(ids) != 2 || ids[0] != "i-model" || ids[1] != "i-build" {
		t.Fatalf("ids = %#v, want [i-model i-build]", ids)
	}
}

type fakeDescribeWorkerInstances struct {
	input *ec2.DescribeInstancesInput
}

func (f *fakeDescribeWorkerInstances) DescribeInstances(
	_ context.Context,
	input *ec2.DescribeInstancesInput,
	_ ...func(*ec2.Options),
) (*ec2.DescribeInstancesOutput, error) {
	f.input = input
	return &ec2.DescribeInstancesOutput{Reservations: []ec2types.Reservation{
		{Instances: []ec2types.Instance{{InstanceId: aws.String("i-worker-a")}}},
		{Instances: []ec2types.Instance{{InstanceId: aws.String("i-worker-b")}, {InstanceId: aws.String("i-worker-a")}}},
	}}, nil
}

func TestDiscoverActiveProjectWorkerInstanceIDsIncludesSelfTerminatingWorkers(t *testing.T) {
	client := &fakeDescribeWorkerInstances{}
	ids, err := discoverActiveProjectWorkerInstanceIDs(context.Background(), client, "prj-test1234")
	if err != nil {
		t.Fatal(err)
	}
	if len(ids) != 2 || ids[0] != "i-worker-a" || ids[1] != "i-worker-b" {
		t.Fatalf("worker ids = %v", ids)
	}
	if client.input == nil || len(client.input.Filters) != 3 {
		t.Fatalf("unexpected discovery input: %+v", client.input)
	}
	filterValues := map[string][]string{}
	for _, filter := range client.input.Filters {
		filterValues[aws.ToString(filter.Name)] = filter.Values
	}
	if got := filterValues["tag:lvx-deploy:project_id"]; len(got) != 1 || got[0] != "prj-test1234" {
		t.Fatalf("project filter = %v", got)
	}
	if got := filterValues["tag:lvx-deploy:lifecycle"]; len(got) != 1 || got[0] != "ephemeral" {
		t.Fatalf("lifecycle filter = %v", got)
	}
	states := filterValues["instance-state-name"]
	if !containsString(states, string(ec2types.InstanceStateNameShuttingDown)) {
		t.Fatalf("state filter does not include shutting-down workers: %v", states)
	}
}

func containsString(values []string, want string) bool {
	for _, value := range values {
		if value == want {
			return true
		}
	}
	return false
}
