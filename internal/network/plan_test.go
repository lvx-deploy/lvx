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
	"testing"

	"lvx-deploy/internal/types/common"
	"lvx-deploy/internal/types/plan"
	"lvx-deploy/internal/types/state"
)

func TestRestoreFromDelete(t *testing.T) {
	t.Run("restores foundation and edge planned for delete", func(t *testing.T) {
		network := plan.Network{
			Foundation: plan.NetworkFoundation{OnDeploy: common.ActionDelete},
			Edge:       plan.NetworkEdge{Enabled: false, OnDeploy: common.ActionDelete},
		}
		if !RestoreFromDelete(&network) {
			t.Fatal("expected network restore to succeed")
		}
		if !network.FoundationEnabled() {
			t.Fatal("expected foundation re-enabled")
		}
		if network.Foundation.OnDeploy != "" {
			t.Fatalf("foundation on_deploy = %q, want empty", network.Foundation.OnDeploy)
		}
		if !network.Edge.Enabled || network.Edge.OnDeploy != "" {
			t.Fatalf("edge = enabled:%v on_deploy:%q, want enabled with empty on_deploy", network.Edge.Enabled, network.Edge.OnDeploy)
		}
	})

	t.Run("returns false when foundation not planned for delete", func(t *testing.T) {
		network := plan.Network{}
		if RestoreFromDelete(&network) {
			t.Fatal("expected restore to fail for unplanned network")
		}
	})
}

func TestRestoreEdgeFromDelete(t *testing.T) {
	network := plan.Network{Edge: plan.NetworkEdge{Enabled: false, OnDeploy: common.ActionDelete}}
	if !RestoreEdgeFromDelete(&network) {
		t.Fatal("expected edge restore to succeed")
	}
	if !network.Edge.Enabled || network.Edge.OnDeploy != "" {
		t.Fatalf("edge = enabled:%v on_deploy:%q, want enabled with empty on_deploy", network.Edge.Enabled, network.Edge.OnDeploy)
	}
}

func TestEdgeDeployed(t *testing.T) {
	stateProj := state.Project{
		Network: state.Network{
			Status: state.NetworkStatusFoundationReady,
			AWS: &state.NetworkAWS{
				Edge: state.NetworkAWSEdge{
					LoadBalancer: &state.NetworkLoadBalancer{
						ARN: "arn:aws:elasticloadbalancing:us-west-2:123:loadbalancer/app/test/abc",
					},
				},
			},
		},
	}
	if !EdgeDeployed(stateProj) {
		t.Fatal("expected network edge deployed when ALB is present in state")
	}
}

func TestEdgeDisableNeeded(t *testing.T) {
	deployedState := state.Project{
		Network: state.Network{
			Status: state.NetworkStatusFoundationReady,
			AWS: &state.NetworkAWS{
				Edge: state.NetworkAWSEdge{
					LoadBalancer: &state.NetworkLoadBalancer{ARN: "arn:...:loadbalancer/app/test/abc"},
				},
			},
		},
	}

	t.Run("enabled edge needs disable", func(t *testing.T) {
		planProj := plan.Project{Network: plan.Network{Edge: plan.NetworkEdge{Enabled: true}}}
		if !EdgeDisableNeeded(planProj, deployedState) {
			t.Fatal("expected disable needed for enabled edge")
		}
	})

	t.Run("disabled edge with resources still needs delete intent", func(t *testing.T) {
		planProj := plan.Project{Network: plan.Network{Edge: plan.NetworkEdge{Enabled: false}}}
		if !EdgeDisableNeeded(planProj, deployedState) {
			t.Fatal("expected disable needed when edge resources remain in state")
		}
	})

	t.Run("disabled edge already planned delete", func(t *testing.T) {
		planProj := plan.Project{Network: plan.Network{Edge: plan.NetworkEdge{
			Enabled:  false,
			OnDeploy: common.ActionDelete,
		}}}
		if EdgeDisableNeeded(planProj, deployedState) {
			t.Fatal("expected no disable needed when already planned DELETE")
		}
	})

	t.Run("disabled edge with no resources", func(t *testing.T) {
		planProj := plan.Project{Network: plan.Network{Edge: plan.NetworkEdge{Enabled: false}}}
		emptyState := state.Project{Network: state.Network{Status: state.NetworkStatusFoundationReady}}
		if EdgeDisableNeeded(planProj, emptyState) {
			t.Fatal("expected no disable needed when edge is not deployed")
		}
	})

	t.Run("disabled edge with stale on_deploy still needs cleanup", func(t *testing.T) {
		planProj := plan.Project{Network: plan.Network{Edge: plan.NetworkEdge{
			Enabled:  false,
			OnDeploy: common.ActionCreate,
		}}}
		emptyState := state.Project{Network: state.Network{Status: state.NetworkStatusFoundationReady}}
		if !EdgeDisableNeeded(planProj, emptyState) {
			t.Fatal("expected disable needed to clear stale on_deploy")
		}
	})
}

func TestDisableEdge(t *testing.T) {
	t.Run("undeployed edge clears on_deploy", func(t *testing.T) {
		planProj := plan.Project{Network: plan.Network{Edge: plan.NetworkEdge{
			Enabled:  true,
			OnDeploy: common.ActionCreate,
		}}}
		stateProj := state.Project{Network: state.Network{Status: state.NetworkStatusFoundationReady}}

		updated, changed := DisableEdge(planProj, stateProj)
		if !changed {
			t.Fatal("expected disable to change plan")
		}
		if updated.Network.Edge.Enabled {
			t.Fatal("expected edge disabled")
		}
		if updated.Network.Edge.OnDeploy != "" {
			t.Fatalf("on_deploy = %q, want empty for undeployed edge", updated.Network.Edge.OnDeploy)
		}
	})

	t.Run("deployed edge plans delete", func(t *testing.T) {
		planProj := plan.Project{Network: plan.Network{Edge: plan.NetworkEdge{Enabled: true}}}
		stateProj := state.Project{
			Network: state.Network{
				Status: state.NetworkStatusReady,
				AWS: &state.NetworkAWS{
					Edge: state.NetworkAWSEdge{
						LoadBalancer: &state.NetworkLoadBalancer{ARN: "arn:...:loadbalancer/app/test/abc"},
					},
				},
			},
		}

		updated, changed := DisableEdge(planProj, stateProj)
		if !changed {
			t.Fatal("expected disable to change plan")
		}
		if updated.Network.Edge.OnDeploy != common.ActionDelete {
			t.Fatalf("on_deploy = %q, want DELETE", updated.Network.Edge.OnDeploy)
		}
	})
}

func TestActiveServicesBlockingEdgeDelete(t *testing.T) {
	stateProj := state.Project{
		Services: []state.Service{{
			Component: state.ComponentID("srv-abc12345"),
			Status:    state.ServiceStatusActive,
		}},
	}

	t.Run("blocks active service not planned delete", func(t *testing.T) {
		planProj := plan.Project{
			Services: []plan.Service{{Component: plan.ComponentID("srv-abc12345")}},
		}
		if got := ActiveServicesBlockingEdgeDelete(planProj, stateProj); len(got) != 1 {
			t.Fatalf("active=%d, want 1", len(got))
		}
	})

	t.Run("allows active service planned delete", func(t *testing.T) {
		planProj := plan.Project{
			Services: []plan.Service{{
				Component: plan.Component{
					ID:       "srv-abc12345",
					OnDeploy: common.ActionDelete,
				},
			}},
		}
		if got := ActiveServicesBlockingEdgeDelete(planProj, stateProj); len(got) != 0 {
			t.Fatalf("active=%d, want 0", len(got))
		}
	})

	t.Run("allows active service with pending scale to zero reconcile", func(t *testing.T) {
		planProj := plan.Project{
			Services: []plan.Service{{
				Component: plan.ComponentID("srv-abc12345"),
				Scaling:   plan.ServiceScaling{MinInstances: 0, MaxInstances: 0},
			}},
		}
		stillRunning := state.Project{
			Services: []state.Service{{
				Component: state.ComponentID("srv-abc12345"),
				Status:    state.ServiceStatusActive,
				AWS: &state.ServiceAWS{
					ReconciledScaling: &state.ServiceReconciledScaling{MinInstances: 1, MaxInstances: 1},
				},
			}},
		}
		if got := ActiveServicesBlockingEdgeDelete(planProj, stillRunning); len(got) != 0 {
			t.Fatalf("active=%d, want 0 when plan is scale-to-zero pending deploy", len(got))
		}
	})

	t.Run("allows active service reconciled scale to zero", func(t *testing.T) {
		planProj := plan.Project{
			Services: []plan.Service{{
				Component: plan.ComponentID("srv-abc12345"),
				Scaling:   plan.ServiceScaling{MinInstances: 0, MaxInstances: 0},
			}},
		}
		scaledDown := state.Project{
			Services: []state.Service{{
				Component: state.ComponentID("srv-abc12345"),
				Status:    state.ServiceStatusActive,
				AWS: &state.ServiceAWS{
					ReconciledScaling: &state.ServiceReconciledScaling{MinInstances: 0, MaxInstances: 0},
				},
			}},
		}
		if got := ActiveServicesBlockingEdgeDelete(planProj, scaledDown); len(got) != 0 {
			t.Fatalf("active=%d, want 0 after scale-to-zero reconcile", len(got))
		}
	})
}

func TestServicesBlockingFoundationDelete(t *testing.T) {
	stateProj := state.Project{
		Services: []state.Service{
			{
				Component: state.ComponentID("srv-active"),
				Status:    state.ServiceStatusActive,
				AWS: &state.ServiceAWS{
					ReconciledScaling: &state.ServiceReconciledScaling{MinInstances: 0, MaxInstances: 0},
				},
			},
			{
				Component: state.ComponentID("srv-error"),
				Status:    state.ServiceStatusError,
			},
		},
	}

	got := ServicesBlockingFoundationDelete(stateProj)
	if len(got) != 2 {
		t.Fatalf("blocking services = %d, want 2", len(got))
	}
	got[0].Status = state.ServiceStatusError
	if stateProj.Services[0].Status != state.ServiceStatusActive {
		t.Fatal("returned blockers must not alias project state")
	}
}

func TestDeleteFoundationBlocksEveryDeployedService(t *testing.T) {
	enabled := true
	planProj := plan.Project{
		Network: plan.Network{
			Foundation: plan.NetworkFoundation{Enabled: &enabled, Cidr: "10.77.0.0/16", ZoneCount: 2},
		},
		Services: []plan.Service{{
			Component: plan.ComponentID("srv-zero"),
			Scaling:   plan.ServiceScaling{MinInstances: 0, MaxInstances: 0},
		}},
	}
	stateProj := state.Project{
		Network: state.Network{Status: state.NetworkStatusReady},
		Services: []state.Service{{
			Component: state.ComponentID("srv-zero"),
			Status:    state.ServiceStatusActive,
			AWS: &state.ServiceAWS{
				ReconciledScaling: &state.ServiceReconciledScaling{MinInstances: 0, MaxInstances: 0},
			},
		}},
	}

	updated, result := Delete(planProj, stateProj)
	if result.Outcome != DeleteOutcomeBlockedActiveServices || result.BlockCount != 1 {
		t.Fatalf("delete result = %+v", result)
	}
	if updated.Network.Foundation.OnDeploy != "" {
		t.Fatalf("foundation on_deploy = %q, want unchanged", updated.Network.Foundation.OnDeploy)
	}
}

func TestPlanEdgeDeleteIfEnabled(t *testing.T) {
	t.Run("enabled edge planned for delete", func(t *testing.T) {
		network := plan.Network{Edge: plan.NetworkEdge{Enabled: true}}
		PlanEdgeDeleteIfEnabled(&network)
		if !network.Edge.Enabled {
			t.Fatal("expected edge enabled until deploy completes")
		}
		if network.Edge.OnDeploy != common.ActionDelete {
			t.Fatalf("on_deploy = %q, want DELETE", network.Edge.OnDeploy)
		}
	})

	t.Run("disabled edge leaves on_deploy empty", func(t *testing.T) {
		network := plan.Network{Edge: plan.NetworkEdge{Enabled: false, OnDeploy: common.ActionDelete}}
		PlanEdgeDeleteIfEnabled(&network)
		if network.Edge.OnDeploy != "" {
			t.Fatalf("on_deploy = %q, want empty", network.Edge.OnDeploy)
		}
	})
}
