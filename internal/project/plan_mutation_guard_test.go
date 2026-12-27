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

package project

import (
	"errors"
	"testing"

	"lvx-deploy/internal/types"
	"lvx-deploy/internal/types/common"
	plantypes "lvx-deploy/internal/types/plan"
)

func TestGuardPlanMutation(t *testing.T) {
	if err := GuardPlanMutation(plantypes.Project{}); err != nil {
		t.Fatalf("empty plan: %v", err)
	}
	if err := GuardPlanMutation(plantypes.Project{OnDeploy: common.ActionDelete}); !errors.Is(err, ErrPlanMutationWhileDeletePending) {
		t.Fatalf("DELETE plan: got %v", err)
	}
}

func TestGuardPlanMutationRuntime(t *testing.T) {
	if err := GuardPlanMutationRuntime(types.Project{}); err != nil {
		t.Fatalf("empty runtime project: %v", err)
	}
	if err := GuardPlanMutationRuntime(types.Project{OnDeploy: common.ActionDelete}); !errors.Is(err, ErrPlanMutationWhileDeletePending) {
		t.Fatalf("DELETE runtime project: got %v", err)
	}
}
