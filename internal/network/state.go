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

import (
	"lvx-deploy/internal/servicescaling"
	"lvx-deploy/internal/types/common"
	"lvx-deploy/internal/types/plan"
	"lvx-deploy/internal/types/state"
)

// Deployed reports whether network foundation resources exist in state.
func Deployed(stateProj state.Project) bool {
	return stateProj.Network.Deployed()
}

// EdgeDeployed reports whether network edge resources exist in state.
func EdgeDeployed(stateProj state.Project) bool {
	return stateProj.Network.EdgeDeployed()
}

// Exists reports whether the plan includes network configuration.
func Exists(planProj plan.Project) bool {
	return planProj.Network.Configured()
}

// ActiveStagingWorkers reports whether model staging or image build workers are active.
func ActiveStagingWorkers(stateProj state.Project) bool {
	if stateProj.Provider.AWS == nil {
		return false
	}
	if stateProj.Provider.AWS.TempEC2Workers.HasActiveStagingWorkers() {
		return true
	}
	return state.HasActiveImageBuildWorkers(stateProj.Images)
}

// ServicesBlockingFoundationDelete returns every service still represented in
// deployed state. Scale-to-zero is sufficient for deleting the shared edge,
// but not the VPC foundation: the service ASG, target group, security group,
// and IAM/bootstrap state must be deleted first regardless of service status.
func ServicesBlockingFoundationDelete(stateProj state.Project) []state.Service {
	return append([]state.Service(nil), stateProj.Services...)
}

// ActiveServicesBlockingEdgeDelete returns ACTIVE services that are not already
// planned on_deploy: DELETE in the plan (same deploy will tear them down first).
func ActiveServicesBlockingEdgeDelete(planProj plan.Project, stateProj state.Project) []state.Service {
	deleting := serviceIDsPlannedDelete(planProj)
	var active []state.Service
	for _, srv := range stateProj.Services {
		if srv.Status != state.ServiceStatusActive {
			continue
		}
		if _, planned := deleting[srv.ID]; planned {
			continue
		}
		if !serviceBlocksEdgeDelete(planProj, srv) {
			continue
		}
		active = append(active, srv)
	}
	return active
}

func serviceBlocksEdgeDelete(planProj plan.Project, stateSrv state.Service) bool {
	planSrv, ok := planServiceByID(planProj, stateSrv.ID)
	if !ok {
		return true
	}
	var reconciled *state.ServiceReconciledScaling
	if stateSrv.AWS != nil {
		reconciled = stateSrv.AWS.ReconciledScaling
	}
	return servicescaling.BlocksNetworkEdgeDelete(planSrv.Scaling, reconciled)
}

func planServiceByID(planProj plan.Project, id string) (plan.Service, bool) {
	for _, srv := range planProj.Services {
		if srv.ID == id {
			return srv, true
		}
	}
	return plan.Service{}, false
}

func serviceIDsPlannedDelete(planProj plan.Project) map[string]struct{} {
	out := make(map[string]struct{})
	for _, srv := range planProj.Services {
		if srv.OnDeploy == common.ActionDelete {
			out[srv.ID] = struct{}{}
		}
	}
	return out
}

// EdgeDisableNeeded reports whether edge delete/disable should update the plan.
func EdgeDisableNeeded(planProj plan.Project, stateProj state.Project) bool {
	if planProj.Network.Edge.OnDeploy == common.ActionDelete {
		return false
	}
	if planProj.Network.Edge.Enabled {
		return true
	}
	if EdgeDeployed(stateProj) {
		return true
	}
	return common.HasOnDeploy(planProj.Network.Edge.OnDeploy)
}
