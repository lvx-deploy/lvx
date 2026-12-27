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

package deploy

import (
	"lvx-deploy/internal/deploy/deployment"
	"testing"

	"lvx-deploy/internal/types"
	"lvx-deploy/internal/types/state"
)

func TestStripServiceJournalResourcesForDeleteStep(t *testing.T) {
	journal := &state.AWSDeployJournal{
		Resources: map[string]state.AWSDeployResource{
			types.ResourceKeyServiceASG: {Name: "asg-name"},
			types.ResourceKeyServiceSG:  {ID: "sg-1"},
		},
	}
	stripServiceJournalResourcesForDeleteStep(journal, types.StepAWSServiceDeleteASG)
	if _, ok := journal.Resources[types.ResourceKeyServiceASG]; ok {
		t.Fatal("expected ASG resource stripped")
	}
	if journal.Resources[types.ResourceKeyServiceSG].ID != "sg-1" {
		t.Fatal("expected security group preserved")
	}
}

func TestRecordServiceStepEventDeleteSuccessStripsResource(t *testing.T) {
	project := testObserved(&types.Project{
		Services: []types.Service{{
			ID: "srv-test",
			State: types.ServiceState{
				DeployJournal: &state.AWSDeployJournal{
					Resources: map[string]state.AWSDeployResource{
						types.ResourceKeyServiceTG: {ARN: "arn:tg"},
					},
				},
			},
		}},
	})
	writer := NewJournalWriter(project)
	writer.MarkServiceRunning(observedServiceRuntime(project.Services[0]), state.OperationDelete, types.StepAWSServiceDeleteStart)

	err := writer.RecordServiceStepEvent("srv-test", state.OperationDelete, deployment.StepEvent{
		StepKey: types.StepAWSServiceDeleteTG,
		Status:  state.StatusSuccess,
	})
	if err != nil {
		t.Fatalf("RecordServiceStepEvent: %v", err)
	}
	journal := project.Services[0].AWS.DeployJournal
	if _, ok := journal.Resources[types.ResourceKeyServiceTG]; ok {
		t.Fatal("expected target group stripped after delete step success")
	}
}

func TestStripNetworkJournalResourcesForDeleteStep(t *testing.T) {
	journal := &state.AWSDeployJournal{
		Resources: map[string]state.AWSDeployResource{
			types.ResourceKeyALB:                    {ARN: "arn:alb"},
			types.ResourceKeyNATEIPAt(0):            {ID: "eipalloc-1"},
			types.ResourceKeyNATGatewayAt(0):        {ID: "nat-1"},
			types.ResourceKeyRouteTablePrivateAt(0): {ID: "rtb-private"},
		},
	}
	stripNetworkJournalResourcesForDeleteStep(journal, types.StepAWSDeleteNATGateway)
	if _, ok := journal.Resources[types.ResourceKeyNATEIPAt(0)]; ok {
		t.Fatal("expected NAT EIP stripped with NAT gateway delete")
	}
	if _, ok := journal.Resources[types.ResourceKeyALB]; !ok {
		t.Fatal("expected ALB preserved")
	}
}
