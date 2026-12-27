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

package network

import "lvx-deploy/internal/types/plan"

// Restore marks a network no longer pending deletion.
func Restore(planProj plan.Project) (plan.Project, bool) {
	if !Exists(planProj) {
		return planProj, false
	}
	if !RestoreFromDelete(&planProj.Network) {
		return planProj, false
	}
	return planProj, true
}

// RestoreEdge marks network edge no longer pending deletion.
func RestoreEdge(planProj plan.Project) (plan.Project, bool) {
	if !Exists(planProj) {
		return planProj, false
	}
	if !RestoreEdgeFromDelete(&planProj.Network) {
		return planProj, false
	}
	return planProj, true
}
