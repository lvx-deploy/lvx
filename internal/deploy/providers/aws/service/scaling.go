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

import (
	"fmt"
	"math"

	"lvx-deploy/internal/servicescaling"
)

const asgScalingPolicyName = "lvx-concurrency-target"

// scalingCapacityPlan is the ASG capacity and autoscaling intent derived from the service plan.
type scalingCapacityPlan struct {
	Min, Max, Desired int32
	// SetDesiredOnUpdate is true when deploy should set DesiredCapacity on an existing ASG
	// (fixed-size services). When false, target-tracking policy owns desired between deploys.
	SetDesiredOnUpdate bool
	AutoscalingEnabled bool
	ConcurrencyTarget  float64
}

func (d *Deployer) scalingCapacityPlan() scalingCapacityPlan {
	n := servicescaling.DeployNorm(d.service.Plan.Scaling, d.service.State.ReconciledScaling)
	desired := n.Min
	if n.Min == 0 && n.Max == 0 {
		desired = 0
	}
	return scalingCapacityPlan{
		Min:                n.Min,
		Max:                n.Max,
		Desired:            desired,
		SetDesiredOnUpdate: n.SetDesiredCap,
		AutoscalingEnabled: n.Elastic,
		ConcurrencyTarget:  d.service.Plan.Scaling.EffectiveConcurrencyTarget(),
	}
}

func validateScalingPlan(p scalingCapacityPlan) error {
	if math.IsNaN(p.ConcurrencyTarget) || math.IsInf(p.ConcurrencyTarget, 0) || p.ConcurrencyTarget < 0 {
		return fmt.Errorf("concurrency_target must be a finite positive number when set")
	}
	if p.ConcurrencyTarget > 0 && p.AutoscalingEnabled && p.Min == 0 {
		return fmt.Errorf("concurrency autoscaling requires a positive minimum instance count")
	}
	if p.AutoscalingEnabled && p.ConcurrencyTarget == 0 {
		return fmt.Errorf("elastic autoscaling requires a positive concurrency_target")
	}
	return nil
}

func (d *Deployer) scalingCapacity() (min, max, desired int32) {
	p := d.scalingCapacityPlan()
	return p.Min, p.Max, p.Desired
}

// bootstrapRequiredCapacity returns the number of instances deploy must observe
// as ready before it can mark bootstrap complete. Fixed-size services own desired
// capacity, while target tracking owns desired capacity for elastic services; in
// the latter case deploy guarantees only the configured minimum.
func (d *Deployer) bootstrapRequiredCapacity() int32 {
	required, _ := servicescaling.BootstrapRequirement(d.service.Plan.Scaling, d.service.State.ReconciledScaling)
	return required
}

func (d *Deployer) bootstrapRequiresExactPopulation() bool {
	_, exact := servicescaling.BootstrapRequirement(d.service.Plan.Scaling, d.service.State.ReconciledScaling)
	return exact
}

func bootstrapPopulationReady(observed, total int, required int32, exact bool) bool {
	return servicescaling.BootstrapPopulationReady(observed, total, required, exact)
}

func scalingPolicyTargetMatches(got, want float64) bool {
	if want <= 0 {
		return false
	}
	return math.Abs(got-want) <= 1e-9*math.Max(1, math.Abs(want))
}

func (d *Deployer) asgScalingPolicyResourceName() string {
	if !d.state.ASGScalingPolicyPresent {
		return ""
	}
	return asgScalingPolicyName
}
