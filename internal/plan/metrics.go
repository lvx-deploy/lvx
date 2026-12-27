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
	"lvx-deploy/internal/planner"
	"lvx-deploy/internal/types/common"
)

// CountOperationActions tallies operations by action kind.
func CountOperationActions(ops []planner.Operation) (creates, updates, deletes, nochange int) {
	for _, op := range ops {
		switch op.Action {
		case common.ActionCreate:
			creates++
		case common.ActionUpdate, common.ActionRepair:
			updates++
		case common.ActionDelete:
			deletes++
		default:
			nochange++
		}
	}
	return creates, updates, deletes, nochange
}
