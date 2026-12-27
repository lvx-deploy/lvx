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

import "lvx-deploy/internal/planner"

// executionOperations returns the ordered ops shown under Order of Operations.
func (f *Formatter) executionOperations() []planner.Operation {
	if len(f.operations) > 0 {
		return f.operations
	}
	if f.diff == nil || f.diff.Plan == nil {
		return nil
	}
	return planner.NewPlanner(f.diff.Plan, f.diff.State).BuildOperations()
}

// pendingOperationCount matches Order of Operations when ops are listed; otherwise diff totals.
func (f *Formatter) pendingOperationCount() int {
	n := 0
	if ops := f.executionOperations(); len(ops) > 0 {
		n = len(orderDisplayStepsFromOperations(ops))
	} else if f.diff != nil {
		n = f.diff.OperationCount()
	}
	if f.projectDeleteDeferredInPlan() {
		n++
	}
	return n
}

// hasPendingOperations returns true when the diff contains at least one
// create, update, or destroy operation across all component types.
func (f *Formatter) hasPendingOperations() bool {
	return f.pendingOperationCount() > 0
}
