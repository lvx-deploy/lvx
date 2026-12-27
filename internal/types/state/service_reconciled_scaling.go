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

package state

import plantypes "lvx-deploy/internal/types/plan"

// ServiceReconciledScaling records the ASG capacity last applied successfully at deploy time.
type ServiceReconciledScaling struct {
	MinInstances      int     `json:"min_instances" yaml:"min_instances"`
	MaxInstances      int     `json:"max_instances" yaml:"max_instances"`
	ConcurrencyTarget float64 `json:"concurrency_target,omitempty" yaml:"concurrency_target,omitempty"`
}

// Matches reports whether the snapshot matches normalized scaling from the plan.
func (r *ServiceReconciledScaling) Matches(scaling plantypes.ServiceScaling, norm ServiceScalingNorm) bool {
	if r == nil {
		return false
	}
	return r.MinInstances == int(norm.Min) &&
		r.MaxInstances == int(norm.Max) &&
		r.ConcurrencyTarget == scaling.EffectiveConcurrencyTarget()
}

// ServiceScalingNorm is normalized capacity derived from plan.ServiceScaling.
type ServiceScalingNorm struct {
	Min, Max      int32
	Elastic       bool
	SetDesiredCap bool
}
