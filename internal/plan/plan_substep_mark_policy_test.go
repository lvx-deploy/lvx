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

package plan

import (
	"strings"
	"testing"

	"lvx-deploy/internal/clioutput/styles"
	"lvx-deploy/internal/deploy/snapshot"
	"lvx-deploy/internal/planner"
	"lvx-deploy/internal/types"
	"lvx-deploy/internal/types/common"
	"lvx-deploy/internal/types/state"
)

func TestPlanInfersSubstepCompletion_KeyRotateIgnoresCreateJournal(t *testing.T) {
	diff := &planner.DiffResult{
		Plan:  &types.Project{ID: "prj-test"},
		State: &types.Project{ID: "prj-test"},
	}
	journal := &state.AWSDeployJournal{
		Operation: state.OperationCreate,
		Status:    state.StatusSuccess,
		Resources: map[string]state.AWSDeployResource{
			types.ResourceKeyKeySecret: {ARN: "arn:secret"},
		},
	}
	op := planner.Operation{
		Action:        common.ActionRotate,
		ComponentType: common.ComponentKindKey,
		ComponentID:   "key-test",
	}
	if snapshot.InfersCompletion(op, diff, journal) {
		t.Fatal("rotate must not infer from create journal")
	}
}

func TestPlanInfersSubstepCompletion_KeyCreateCompactPartial(t *testing.T) {
	diff := &planner.DiffResult{
		Plan: &types.Project{ID: "prj-test"},
		State: &types.Project{
			ID: "prj-test",
			Keys: []types.Key{{
				ID:   "key-test",
				Plan: types.KeyConfig{Name: "dev"},
				State: state.Key{
					Status: state.KeyStatusError,
					AWS:    &state.KeyAWS{},
				},
			}},
		},
	}
	journal := &state.AWSDeployJournal{
		Operation: state.OperationCreate,
		Status:    state.StatusSuccess,
		Resources: map[string]state.AWSDeployResource{
			types.ResourceKeyKeySecret: {ARN: "arn:secret"},
		},
	}
	op := planner.Operation{
		Action:        common.ActionCreate,
		ComponentType: common.ComponentKindKey,
		ComponentID:   "key-test",
	}
	if !snapshot.InfersCompletion(op, diff, journal) {
		t.Fatal("create with compact journal should infer while key not ACTIVE")
	}
}

func TestPlanInfersSubstepCompletion_ServiceUpdateNever(t *testing.T) {
	diff := &planner.DiffResult{}
	journal := &state.AWSDeployJournal{
		Operation: state.OperationCreate,
		Status:    state.StatusSuccess,
	}
	op := planner.Operation{
		Action:        common.ActionUpdate,
		ComponentType: common.ComponentKindService,
		ComponentID:   "srv-test",
	}
	if snapshot.InfersCompletion(op, diff, journal) {
		t.Fatal("service update must not infer completion")
	}
}

func TestFormatKeyRotateOrderOfOpsAllPending(t *testing.T) {
	diff := &planner.DiffResult{
		Plan: &types.Project{ID: "prj-test"},
		State: &types.Project{
			ID: "prj-test",
			Keys: []types.Key{{
				ID:   "key-g832ltfa",
				Plan: types.KeyConfig{Name: "tiny_k", EndpointID: "ept-test"},
				State: state.Key{
					Status: state.KeyStatusActive,
					AWS: &state.KeyAWS{
						SecretARN: "arn:aws:secretsmanager:us-west-2:111:secret:x",
					},
				},
			}},
		},
	}
	journal := &state.AWSDeployJournal{
		Operation: state.OperationCreate,
		Status:    state.StatusSuccess,
		Resources: map[string]state.AWSDeployResource{
			types.ResourceKeyKeySecret: {ARN: "arn:aws:secretsmanager:us-west-2:111:secret:x"},
		},
	}
	diff.State.Keys[0].State.AWS.DeployJournal = journal

	f := &Formatter{diff: diff, sty: styles.New(false), verbose: true}
	op := planner.Operation{
		Number:        1,
		Total:         1,
		Action:        common.ActionRotate,
		ComponentType: common.ComponentKindKey,
		ComponentID:   "key-g832ltfa",
		ComponentName: "tiny_k",
	}
	got := f.formatOrderOfOperationsFromOp(op, journal)
	if strings.Contains(got, "[✓]") {
		t.Fatalf("key rotate preview must not show success marks:\n%s", got)
	}
	for _, label := range []string{
		"Verify linked endpoint is ACTIVE",
		"Rotate API key in Secrets Manager",
	} {
		if !strings.Contains(got, "• "+label) {
			t.Fatalf("missing pending mark for %q:\n%s", label, got)
		}
	}
}
