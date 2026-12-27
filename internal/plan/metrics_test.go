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
	"testing"

	"lvx-deploy/internal/planner"
	"lvx-deploy/internal/types/common"
)

func TestCountOperationActions(t *testing.T) {
	ops := []planner.Operation{
		{Action: common.ActionCreate},
		{Action: common.ActionUpdate},
		{Action: common.ActionRepair},
		{Action: common.ActionDelete},
		{Action: common.ActionNoop},
	}
	creates, updates, deletes, nochange := CountOperationActions(ops)
	if creates != 1 || updates != 2 || deletes != 1 || nochange != 1 {
		t.Fatalf("creates=%d updates=%d deletes=%d nochange=%d", creates, updates, deletes, nochange)
	}
}
