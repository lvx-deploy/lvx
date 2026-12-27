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
	"reflect"
	"testing"

	"lvx-deploy/internal/repository"
	"lvx-deploy/internal/types"
	"lvx-deploy/internal/types/common"
	"lvx-deploy/internal/types/plan"
	"lvx-deploy/internal/types/state"
)

func TestOrchestrator_StateOnlyComponentsSurviveSaveReload(t *testing.T) {
	for _, test := range []struct {
		name                      string
		services, endpoints, keys int
	}{
		{name: "retained control", services: 1, endpoints: 1, keys: 1},
		{name: "omitted key", services: 1, endpoints: 1},
		{name: "omitted endpoint and key", services: 1},
		{name: "omitted service branch"},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Chdir(t.TempDir())
			repo := repository.New()
			writeKeyAuthReconcileFixture(t, repo, "")
			observed, desired, err := repo.ReadBothProjects()
			if err != nil {
				t.Fatal(err)
			}
			observed.Services[0].AWS.DeployJournal = &state.AWSDeployJournal{
				Version: 1, Operation: state.OperationCreate, Status: state.StatusSuccess,
				Resources: map[string]state.AWSDeployResource{
					types.ResourceKeyServiceASG: {Name: "asg-retained"},
					types.ResourceKeyServiceLT:  {ID: "lt-retained"},
					types.ResourceKeyServiceTG:  {ARN: "arn:target-group:retained"},
				},
			}
			observed.Endpoints[0].AWS.TargetGroupARN = "arn:target-group:retained"
			observed.Endpoints[0].AWS.ListenerARN = "arn:listener:retained"
			observed.Endpoints[0].AWS.ListenerRuleARN = "arn:rule:retained"
			observed.Endpoints[0].AWS.DeployJournal = &state.AWSDeployJournal{
				Version: 1, Operation: state.OperationCreate, Status: state.StatusSuccess,
				Resources: map[string]state.AWSDeployResource{
					types.ResourceKeyEndpointListenerRule: {ARN: "arn:rule:retained"},
				},
			}
			observed.Keys[0].AWS.DeployJournal = &state.AWSDeployJournal{
				Version: 1, Operation: state.OperationCreate, Status: state.StatusSuccess,
				Resources: map[string]state.AWSDeployResource{
					types.ResourceKeyKeySecret: {ARN: observed.Keys[0].AWS.SecretARN},
				},
			}
			if err := repo.WriteState(observed); err != nil {
				t.Fatal(err)
			}
			// Read an independent normalized snapshot before the orchestrator can
			// mutate any aliased maps/pointers. Root timestamps are not the contract.
			want, err := repo.ReadState()
			if err != nil {
				t.Fatal(err)
			}

			// Remove dependents with their parent to keep the desired graph valid.
			// The file remains present: this is omission, not missing-plan recovery.
			desired.Services = desired.Services[:test.services]
			desired.Endpoints = desired.Endpoints[:test.endpoints]
			desired.Keys = desired.Keys[:test.keys]
			if err := repo.WritePlan(desired); err != nil {
				t.Fatal(err)
			}
			for pass := 0; pass < 2; pass++ {
				o := readKeyAuthReconcileOrchestrator(t, repo, stubCloudProvider{})
				mergedPlan := repository.PlanFromRuntime(*o.Project)
				assertStateOnlyPlanComponents(t, mergedPlan, desired)
				assertStateOnlyObservedComponents(t, *o.StateProject, want)
				for _, op := range o.ExecutionPlan.Operations {
					if op.Action == common.ActionDelete {
						t.Fatalf("plan omission synthesized a delete: %+v", op)
					}
					switch op.ComponentType {
					case common.ComponentKindService, common.ComponentKindEndpoint, common.ComponentKindKey:
						t.Fatalf("settled or omitted component acquired work: %+v", op)
					}
				}
				// Auth-manifest reconciliation may be pending after omission. This
				// test exercises local checkpoints, not provider or auth-policy apply.
				if err := o.saveProjects(); err != nil {
					t.Fatalf("save pass %d: %v", pass, err)
				}
				gotState, gotPlan, err := repo.ReadBothProjects()
				if err != nil {
					t.Fatal(err)
				}
				assertStateOnlyObservedComponents(t, gotState, want)
				assertStateOnlyPlanComponents(t, gotPlan, desired)
			}
		})
	}
}

func assertStateOnlyObservedComponents(t *testing.T, got, want state.Project) {
	t.Helper()
	if !reflect.DeepEqual(got.Services, want.Services) {
		t.Errorf("service state was changed or dropped: got %+v, want %+v", got.Services, want.Services)
	}
	if !reflect.DeepEqual(got.Endpoints, want.Endpoints) {
		t.Errorf("endpoint state was changed or dropped: got %+v, want %+v", got.Endpoints, want.Endpoints)
	}
	if !reflect.DeepEqual(got.Keys, want.Keys) {
		t.Errorf("key state was changed or dropped: got %+v, want %+v", got.Keys, want.Keys)
	}
}

func assertStateOnlyPlanComponents(t *testing.T, got, want plan.Project) {
	t.Helper()
	// Compare identity/intent through typed Component fields; effective logging
	// defaults may be materialized during merge and are irrelevant to omission.
	var gotComponents, wantComponents []plan.Component
	for _, service := range got.Services {
		gotComponents = append(gotComponents, service.Component)
	}
	for _, endpoint := range got.Endpoints {
		gotComponents = append(gotComponents, endpoint.Component)
	}
	for _, key := range got.Keys {
		gotComponents = append(gotComponents, key.Component)
	}
	for _, service := range want.Services {
		wantComponents = append(wantComponents, service.Component)
	}
	for _, endpoint := range want.Endpoints {
		wantComponents = append(wantComponents, endpoint.Component)
	}
	for _, key := range want.Keys {
		wantComponents = append(wantComponents, key.Component)
	}
	if !reflect.DeepEqual(gotComponents, wantComponents) {
		t.Fatalf("plan resurrected omitted components or changed their intent: got %+v, want %+v", gotComponents, wantComponents)
	}
}
