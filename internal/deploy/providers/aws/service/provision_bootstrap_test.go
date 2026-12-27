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
	"testing"

	"lvx-deploy/internal/types"
	"lvx-deploy/internal/types/common"
	"lvx-deploy/internal/types/plan"
	"lvx-deploy/internal/types/state"
)

func TestProvisionRequiresBootstrap_CreateAlways(t *testing.T) {
	d := &Deployer{
		service: types.Service{
			OnDeploy: common.ActionCreate,
			State:    types.ServiceState{Status: state.ServiceStatusActive},
		},
	}
	if !d.provisionRequiresBootstrap(nil, nil) {
		t.Fatal("CREATE should require bootstrap")
	}
}

func TestProvisionRequiresBootstrap_TargetOnlyUpdate(t *testing.T) {
	d := &Deployer{
		service: types.Service{
			OnDeploy: common.ActionUpdate,
			State:    types.ServiceState{Status: state.ServiceStatusActive},
		},
	}
	audit := &ServiceAuditResult{
		Observed: ObservedServiceState{
			ASGCapacityKnown: true,
			ASGMinSize:       1,
			ASGMaxSize:       5,
		},
	}
	executed := map[string]bool{
		types.StepAWSServiceCreateASGScalingPolicy: true,
	}
	if d.provisionRequiresBootstrap(audit, executed) {
		t.Fatal("target-only UPDATE should skip bootstrap")
	}
}

func TestProvisionRequiresBootstrap_FixedSizeASGUpdate(t *testing.T) {
	d := &Deployer{
		service: types.Service{
			OnDeploy: common.ActionUpdate,
			State:    types.ServiceState{Status: state.ServiceStatusActive},
			Plan: types.ServiceConfig{
				Scaling: plan.ServiceScaling{MinInstances: 2, MaxInstances: 2},
			},
		},
	}
	executed := map[string]bool{types.StepAWSServiceCreateASG: true}
	if !d.provisionRequiresBootstrap(&ServiceAuditResult{}, executed) {
		t.Fatal("fixed-size ASG reconcile should require bootstrap")
	}
}

func TestProvisionRequiresBootstrap_ElasticMinIncrease(t *testing.T) {
	d := &Deployer{
		service: types.Service{
			OnDeploy: common.ActionUpdate,
			State:    types.ServiceState{Status: state.ServiceStatusActive},
			Plan: types.ServiceConfig{
				Scaling: plan.ServiceScaling{MinInstances: 3, MaxInstances: 5},
			},
		},
	}
	audit := &ServiceAuditResult{
		Observed: ObservedServiceState{ASGCapacityKnown: true, ASGMinSize: 1},
	}
	executed := map[string]bool{types.StepAWSServiceCreateASG: true}
	if !d.provisionRequiresBootstrap(audit, executed) {
		t.Fatal("elastic min increase should require bootstrap")
	}
}

func TestProvisionRequiresBootstrap_ElasticMaxOnly(t *testing.T) {
	d := &Deployer{
		service: types.Service{
			OnDeploy: common.ActionUpdate,
			State:    types.ServiceState{Status: state.ServiceStatusActive},
			Plan: types.ServiceConfig{
				Scaling: plan.ServiceScaling{MinInstances: 1, MaxInstances: 10},
			},
		},
	}
	audit := &ServiceAuditResult{
		Observed: ObservedServiceState{ASGCapacityKnown: true, ASGMinSize: 1, ASGMaxSize: 5},
	}
	executed := map[string]bool{types.StepAWSServiceCreateASG: true}
	if d.provisionRequiresBootstrap(audit, executed) {
		t.Fatal("elastic max-only ASG update should skip bootstrap")
	}
}

func TestProvisionRequiresBootstrap_ScaleToZeroSkips(t *testing.T) {
	d := &Deployer{
		service: types.Service{
			OnDeploy: common.ActionUpdate,
			State: types.ServiceState{
				Status:            state.ServiceStatusActive,
				ReconciledScaling: &state.ServiceReconciledScaling{MinInstances: 1, MaxInstances: 1},
			},
			Plan: types.ServiceConfig{
				Scaling: plan.ServiceScaling{MinInstances: 0, MaxInstances: 0},
			},
		},
	}
	audit := &ServiceAuditResult{
		Observed: ObservedServiceState{ASGCapacityKnown: true, ASGMinSize: 1, ASGMaxSize: 1},
	}
	executed := map[string]bool{
		types.StepAWSServiceCreateLT:  true,
		types.StepAWSServiceCreateASG: true,
	}
	if d.provisionRequiresBootstrap(audit, executed) {
		t.Fatal("scale-to-zero UPDATE should skip bootstrap even when the launch template was refreshed")
	}
}

func TestProvisionRequiresBootstrap_FailedRetryScaleToZeroSkips(t *testing.T) {
	d := &Deployer{
		service: types.Service{
			OnDeploy: common.ActionUpdate,
			State: types.ServiceState{
				Status:            state.ServiceStatusError,
				ReconciledScaling: &state.ServiceReconciledScaling{MinInstances: 1, MaxInstances: 1},
			},
			Plan: types.ServiceConfig{
				Scaling: plan.ServiceScaling{MinInstances: 0, MaxInstances: 0},
			},
		},
	}
	executed := map[string]bool{
		types.StepAWSServiceCreateLT:  true,
		types.StepAWSServiceCreateASG: true,
	}
	if d.provisionRequiresBootstrap(&ServiceAuditResult{}, executed) {
		t.Fatal("failed service retry scaled to zero should not wait for an instance")
	}
}
