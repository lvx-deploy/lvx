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

	"lvx-deploy/internal/types"
	"lvx-deploy/internal/types/common"
	"lvx-deploy/internal/types/state"
)

func TestBuildExpectedTopology_DefaultsWhenOptionalFieldsAbsent(t *testing.T) {
	plan := types.NetworkConfig{}

	got, err := BuildExpectedTopology("prj-1", "us-west-2", plan)
	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}

	if got.Subnets.PublicRequired != 0 {
		t.Fatalf("expected zero public subnets when zone count unset, got %d", got.Subnets.PublicRequired)
	}

	if got.VPC.Required != true {
		t.Fatal("expected VPC to be required")
	}

	if got.Exposure != "internet-facing" {
		t.Fatalf("expected internet-facing exposure mode, got %q", got.Exposure)
	}

	if got.ALB.Required {
		t.Fatal("expected ALB not required when edge is disabled")
	}
	if got.NAT.Required {
		t.Fatal("expected NAT not required when edge is disabled")
	}
}

func TestBuildExpectedTopology_EdgeEnabled(t *testing.T) {
	plan := types.NetworkConfig{
		Foundation: types.NetworkFoundationConfig{ZoneCount: 2},
		Edge:       types.NetworkEdgeConfig{Enabled: true},
	}

	got, err := BuildExpectedTopology("prj-1", "us-west-2", plan)
	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}

	if !got.ALB.Required {
		t.Fatal("expected ALB required when edge enabled")
	}
	if !got.NAT.Required {
		t.Fatal("expected NAT required when edge enabled")
	}
	if !got.RouteTables.PrivateRequired {
		t.Fatal("expected private route table required when edge enabled")
	}
	if got.TargetGroup.Required {
		t.Fatal("expected network target group not required when edge enabled")
	}
	if got.Subnets.PrivateRequired != 2 {
		t.Fatalf("expected 2 private subnets, got %d", got.Subnets.PrivateRequired)
	}
	if got.NAT.Mode != common.NATModeSingle {
		t.Fatalf("expected default NAT mode single, got %q", got.NAT.Mode)
	}
	if got.NAT.GatewayCount != 1 {
		t.Fatalf("expected 1 NAT gateway for single mode, got %d", got.NAT.GatewayCount)
	}
}

func TestBuildExpectedTopology_PerAZNATMode(t *testing.T) {
	plan := types.NetworkConfig{
		Foundation: types.NetworkFoundationConfig{ZoneCount: 2},
		Edge: types.NetworkEdgeConfig{
			Enabled: true,
			Egress: types.NetworkEdgeEgressConfig{
				NATMode: common.NATModePerAZ,
			},
		},
	}

	got, err := BuildExpectedTopology("prj-1", "us-west-2", plan)
	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if got.NAT.GatewayCount != 2 {
		t.Fatalf("expected 2 NAT gateways for per_az with 2 zones, got %d", got.NAT.GatewayCount)
	}
	if got.NAT.PrivateRTCount != 2 {
		t.Fatalf("expected 2 private route tables, got %d", got.NAT.PrivateRTCount)
	}
}

func TestEdgeSteps_OrderIncludesNATBeforeALB(t *testing.T) {
	d := &Deployer{}
	steps := d.edgeSteps()
	if len(steps) != len(types.AWSNetworkEdgeStepOrder) {
		t.Fatalf("expected %d edge steps, got %d", len(types.AWSNetworkEdgeStepOrder), len(steps))
	}
	for i, want := range types.AWSNetworkEdgeStepOrder {
		if steps[i].key != want {
			t.Fatalf("step %d: expected %q, got %q", i, want, steps[i].key)
		}
	}
	if steps[len(steps)-1].key != types.StepAWSReconcileEdgeWAF {
		t.Fatalf("expected WAF reconcile last, got %q", steps[len(steps)-1].key)
	}
}

func TestStepsFromOrder_EdgeDeleteIncludesNAT(t *testing.T) {
	d := &Deployer{}
	steps := d.stepsFromOrder(types.AWSNetworkEdgeDeleteStepOrder)
	if len(steps) != len(types.AWSNetworkEdgeDeleteStepOrder) {
		t.Fatalf("expected %d edge delete steps, got %d", len(types.AWSNetworkEdgeDeleteStepOrder), len(steps))
	}
	if steps[0].Key != types.StepAWSDeleteListenerHTTP {
		t.Fatalf("expected listener delete first, got %q", steps[0].Key)
	}

	natIdx, privRTIdx := -1, -1
	for i, step := range steps {
		switch step.Key {
		case types.StepAWSDeleteNATGateway:
			natIdx = i
		case types.StepAWSDeleteRouteTablesPrivate:
			privRTIdx = i
		}
	}
	if natIdx < 0 || privRTIdx < 0 {
		t.Fatalf("expected NAT and private route table delete steps, got %#v", steps)
	}
	if natIdx > privRTIdx {
		t.Fatalf("expected NAT delete before private route table delete")
	}
}

func TestBuildStepReadiness_NATStepsWhenEdgeRequired(t *testing.T) {
	expected, err := BuildExpectedTopology("prj-1", "us-west-2", types.NetworkConfig{
		Foundation: types.NetworkFoundationConfig{ZoneCount: 1},
		Edge:       types.NetworkEdgeConfig{Enabled: true},
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	readiness := buildStepReadiness(expected, ObservedNetworkState{}, false)
	for _, key := range []string{
		types.StepAWSCreateNATEIP,
		types.StepAWSCreateNATGateway,
		types.StepAWSCreateRouteTablesPrivate,
		types.StepAWSAttachNATRoutesPrivate,
		types.StepAWSAssociateRoutesPrivate,
	} {
		if readiness[key] {
			t.Fatalf("expected %s to be not ready without observed NAT resources", key)
		}
	}

	observed := ObservedNetworkState{
		NATEIPs:             []state.AWSDeployResource{{ID: "eipalloc-1"}},
		NATGateways:         []state.AWSDeployResource{{ID: "nat-1"}},
		PrivateRouteTables:  []state.AWSDeployResource{{ID: "rtb-private-1"}},
		PrivateSubnets:      []state.AWSDeployResource{{ID: "subnet-private-1"}},
		PrivateRoutingReady: false,
	}
	readiness = buildStepReadiness(expected, observed, false)
	if !readiness[types.StepAWSCreateNATEIP] {
		t.Fatal("expected NAT EIP step ready")
	}
	if !readiness[types.StepAWSCreateNATGateway] {
		t.Fatal("expected NAT Gateway step ready")
	}
	if readiness[types.StepAWSAssociateRoutesPrivate] {
		t.Fatal("expected private route association not ready without PrivateRoutingReady")
	}

	observed.PrivateRoutingReady = true
	readiness = buildStepReadiness(expected, observed, false)
	if !readiness[types.StepAWSAssociateRoutesPrivate] {
		t.Fatal("expected private route association step ready when associations observed")
	}
}
