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

package instance

import (
	"context"

	"lvx-deploy/internal/clioutput"
	"lvx-deploy/internal/instancepolicy"
	"lvx-deploy/internal/types"
	"lvx-deploy/internal/types/plan"
	"lvx-deploy/internal/types/state"
)

// ReconcileReport is the plan-file result of an unchecked-default reconcile.
// Infos and Warnings are plain sentences for the plan document tail (no status glyphs).
type ReconcileReport struct {
	Changed  bool
	Infos    []string
	Warnings []string
}

// ReconcileDefaults rewrites planned images and services that still use the
// unchecked g5.xlarge default when EC2 offerings show a close same-architecture substitute.
// Callers render Infos and Warnings in the plan document, after the body and before the command hint.
func ReconcileDefaults(ctx context.Context, planProj *plan.Project, stateProj *state.Project) (ReconcileReport, error) {
	if planProj == nil {
		return ReconcileReport{}, nil
	}
	project := &types.Project{Provider: planProj.Provider}
	offerings := lookupRegionOfferings(ctx, project)
	if !offerings.Checked {
		return ReconcileReport{}, nil
	}
	if offerings.ShapesErr != nil {
		return ReconcileReport{}, offerings.ShapesErr
	}
	shapes := offeredNVIDIAShapesForRegion(ctx, project, offerings)
	result := instancepolicy.Reconcile(planProj, stateProj, offerings, shapes)
	return ReconcileReport{
		Changed:  result.Changed,
		Infos:    clioutput.InstanceReconcileInfoLines(result.Notices),
		Warnings: clioutput.InstanceReconcileWarningLines(result.Warnings),
	}, nil
}
