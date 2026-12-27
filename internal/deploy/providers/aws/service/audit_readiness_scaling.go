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

package service

// asgCreateReady reports whether the ASG create/reconcile step can be skipped.
func asgCreateReady(observed ObservedServiceState, plan scalingCapacityPlan) bool {
	if !isPresentName(observed.ASG) {
		return false
	}
	if !observed.ASGCapacityKnown {
		return false
	}
	if observed.ASGHealthCheckGracePeriod != asgHealthCheckGracePeriod {
		return false
	}
	if observed.ASGMinSize != plan.Min || observed.ASGMaxSize != plan.Max {
		return false
	}
	if plan.AutoscalingEnabled {
		return true
	}
	return observed.ASGDesiredCapacity == plan.Desired
}

// asgScalingPolicyReady reports whether the concurrency policy step can be skipped.
func asgScalingPolicyReady(observed ObservedServiceState, plan scalingCapacityPlan) bool {
	if !isPresentName(observed.ASG) {
		return false
	}
	if !plan.AutoscalingEnabled {
		if !observed.ASGScalingPolicyTargetKnown {
			return false
		}
		return !observed.ASGScalingPolicyPresent
	}
	if !observed.ASGScalingPolicyTargetKnown {
		return false
	}
	if !observed.ASGScalingPolicyPresent || !observed.ASGScalingPolicySpecMatches {
		return false
	}
	return scalingPolicyTargetMatches(observed.ASGScalingPolicyTargetValue, plan.ConcurrencyTarget)
}
