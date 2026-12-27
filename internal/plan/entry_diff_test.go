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

import (
	"testing"

	"lvx-deploy/internal/planner"
	"lvx-deploy/internal/planpreview"
	"lvx-deploy/internal/types"
	"lvx-deploy/internal/types/common"
	plantypes "lvx-deploy/internal/types/plan"
	"lvx-deploy/internal/types/state"
)

func TestEntryDiffForOperation_ServiceCreate(t *testing.T) {
	svc := types.Service{
		ID:       "srv-test0001",
		OnDeploy: common.ActionCreate,
		Plan: types.ServiceConfig{
			Name:    "api",
			ImageID: "img-test0001",
			Scaling: plantypes.ServiceScaling{MinInstances: 1, MaxInstances: 1},
		},
	}
	op := planner.Operation{
		Action:        common.ActionCreate,
		ComponentType: common.ComponentKindService,
		Component:     svc,
	}
	ctx := EntryDiffContext{Diff: &planner.DiffResult{Plan: &types.Project{ID: "prj-test"}}}

	before, after, ok := EntryDiffForOperation(op, ctx)
	if !ok || before != nil {
		t.Fatalf("create: before=%v ok=%v", before, ok)
	}
	entry, okEntry := after.(plantypes.Service)
	if !okEntry || entry.ID != "srv-test0001" || entry.OnDeploy != common.ActionCreate {
		t.Fatalf("after entry: %+v ok=%v", after, okEntry)
	}
}

func TestEntryDiffForOperation_ServiceUpdate_Scaling(t *testing.T) {
	svc := types.Service{
		ID:       "srv-test0001",
		OnDeploy: common.ActionUpdate,
		Plan: types.ServiceConfig{
			Name:    "api",
			ImageID: "img-test0001",
			Scaling: plantypes.ServiceScaling{MinInstances: 2, MaxInstances: 4, ConcurrencyTarget: 1.8},
		},
		State: types.ServiceState{
			Status:            state.ServiceStatusActive,
			ReconciledLogging: &state.ServiceReconciledLogging{UsageEnabled: true, UsageRetentionDays: 7},
			ReconciledScaling: &state.ServiceReconciledScaling{
				MinInstances:      1,
				MaxInstances:      1,
				ConcurrencyTarget: 1.8,
			},
		},
	}
	op := planner.Operation{
		Action:        common.ActionUpdate,
		ComponentType: common.ComponentKindService,
		Component:     svc,
	}
	ctx := EntryDiffContext{Diff: &planner.DiffResult{Plan: &types.Project{ID: "prj-test"}}}

	before, after, ok := EntryDiffForOperation(op, ctx)
	if !ok {
		t.Fatal("expected ok")
	}
	b, okB := before.(plantypes.Service)
	a, okA := after.(plantypes.Service)
	if !okB || !okA {
		t.Fatalf("types: before=%T after=%T", before, after)
	}
	if b.Scaling.MinInstances != 1 || a.Scaling.MinInstances != 2 {
		t.Fatalf("scaling before=%+v after=%+v", b.Scaling, a.Scaling)
	}
	if b.OnDeploy != "" || a.OnDeploy != "" {
		t.Fatalf("on_deploy stripped: before=%q after=%q", b.OnDeploy, a.OnDeploy)
	}
}

func TestEntryDiffForOperation_ServiceUpdate_NoOp(t *testing.T) {
	scaling := plantypes.ServiceScaling{MinInstances: 1, MaxInstances: 2, ConcurrencyTarget: 1.8}
	svc := types.Service{
		ID:       "srv-test0001",
		OnDeploy: common.ActionUpdate,
		Plan:     types.ServiceConfig{Name: "api", ImageID: "img-x", Scaling: scaling},
		State: types.ServiceState{
			Status:            state.ServiceStatusActive,
			ReconciledLogging: &state.ServiceReconciledLogging{UsageEnabled: true, UsageRetentionDays: 7},
			ReconciledScaling: &state.ServiceReconciledScaling{
				MinInstances:      1,
				MaxInstances:      2,
				ConcurrencyTarget: 1.8,
			},
		},
	}
	op := planner.Operation{
		Action:        common.ActionUpdate,
		ComponentType: common.ComponentKindService,
		Component:     svc,
	}
	_, _, ok := EntryDiffForOperation(op, EntryDiffContext{Diff: &planner.DiffResult{}})
	if ok {
		t.Fatal("expected no diff when reconcile matches plan")
	}
}

func TestEntryDiffForOperation_SkipRotateAndRewire(t *testing.T) {
	ctx := EntryDiffContext{Diff: &planner.DiffResult{}}

	_, _, ok := EntryDiffForOperation(planner.Operation{
		Action:        common.ActionRotate,
		ComponentType: common.ComponentKindKey,
		Component:     types.Key{ID: "key-test0001"},
	}, ctx)
	if ok {
		t.Fatal("rotate should skip")
	}

	_, _, ok = EntryDiffForOperation(planner.Operation{
		Action:        common.ActionUpdate,
		ComponentType: common.ComponentKindEndpoint,
		ComponentName: "public",
		Rewire:        true,
		Component:     types.Endpoint{ID: "ept-test0001"},
	}, ctx)
	if ok {
		t.Fatal("rewire should skip")
	}
}

func TestEntryDiffForOperation_ImageRebuildFingerprint(t *testing.T) {
	planImg := plantypes.Image{
		Component:    plantypes.Component{ID: "img-test1234", Name: "sim", OnDeploy: common.ActionUpdate},
		ModelID:      "mdl-test1234",
		InstanceType: "g5.xlarge",
		Resolved:     &plantypes.ImageResolution{Fingerprint: "fp-new"},
	}
	ctx := EntryDiffContext{Diff: &planner.DiffResult{
		Plan: &types.Project{
			Assets: types.ProjectAssets{
				StateImages: []state.Image{{
					Component: state.ComponentID("img-test1234"),
					Status:    state.ImageStatusReady,
					Build: state.ImageBuild{
						Destination: state.ImageDestination{Fingerprint: "fp-old"},
					},
				}},
			},
		},
	}}
	op := planner.Operation{
		Action:        common.ActionStaging,
		ComponentType: common.ComponentKindImage,
		Component:     planImg,
	}
	before, after, ok := EntryDiffForOperation(op, ctx)
	if !ok {
		t.Fatal("expected ok")
	}
	b, okB := before.(plantypes.Image)
	a, okA := after.(plantypes.Image)
	if !okB || !okA {
		t.Fatalf("types before=%T after=%T", before, after)
	}
	if b.Resolved.Fingerprint != "fp-old" || a.Resolved.Fingerprint != "fp-new" {
		t.Fatalf("fingerprints before=%q after=%q", b.Resolved.Fingerprint, a.Resolved.Fingerprint)
	}
}

func TestEntryDiffForOperation_NetworkFoundationCreate(t *testing.T) {
	net := &types.Network{
		Plan: types.NetworkConfig{
			Foundation: types.NetworkFoundationConfig{
				OnDeploy:  common.ActionCreate,
				Enabled:   false,
				CIDR:      plantypes.DefaultNetworkCIDR,
				ZoneCount: plantypes.DefaultNetworkZoneCount,
			},
		},
	}
	op := planner.Operation{
		Action:        common.ActionCreate,
		ComponentType: common.ComponentKindNetwork,
		ComponentID:   planner.NetworkFoundationComponentID,
		Component:     net,
	}
	before, after, ok := EntryDiffForOperation(op, EntryDiffContext{Diff: &planner.DiffResult{Plan: &types.Project{}}})
	if !ok {
		t.Fatal("expected ok")
	}
	b, okB := before.(planpreview.NetworkFoundationPlanSnippet)
	a, okA := after.(planpreview.NetworkFoundationPlanSnippet)
	if !okB || !okA {
		t.Fatalf("types before=%T after=%T", before, after)
	}
	beforeNet := plantypes.Network{Foundation: b.Network.Foundation}
	afterNet := plantypes.Network{Foundation: a.Network.Foundation}
	if beforeNet.FoundationEnabled() || !afterNet.FoundationEnabled() {
		t.Fatalf("enabled before=%v after=%v", beforeNet.FoundationEnabled(), afterNet.FoundationEnabled())
	}
}

func TestEntryDiffForOperation_NetworkEdgeCreate(t *testing.T) {
	net := &types.Network{
		Plan: types.NetworkConfig{
			Edge: types.NetworkEdgeConfig{
				OnDeploy: common.ActionCreate,
				Enabled:  false,
				WAF: types.NetworkEdgeWAFConfig{
					RateLimitPerFiveMin: 2000,
				},
			},
		},
	}
	op := planner.Operation{
		Action:        common.ActionCreate,
		ComponentType: common.ComponentKindNetwork,
		ComponentID:   planner.NetworkEdgeComponentID,
		Component:     net,
	}
	before, after, ok := EntryDiffForOperation(op, EntryDiffContext{Diff: &planner.DiffResult{Plan: &types.Project{}}})
	if !ok {
		t.Fatal("expected ok")
	}
	b, okB := before.(plantypes.Network)
	a, okA := after.(plantypes.Network)
	if !okB || !okA {
		t.Fatalf("types before=%T after=%T", before, after)
	}
	if b.Edge.Enabled || !a.Edge.Enabled {
		t.Fatalf("edge enabled before=%v after=%v", b.Edge.Enabled, a.Edge.Enabled)
	}
	if b.Edge.WAF.RateLimitPerFiveMin != 2000 || a.Edge.WAF.RateLimitPerFiveMin != 2000 {
		t.Fatalf("waf rate before=%d after=%d, want 2000 unchanged in plan diff projection",
			b.Edge.WAF.RateLimitPerFiveMin, a.Edge.WAF.RateLimitPerFiveMin)
	}
}

func TestEntryDiffForOperation_NetworkEdgeWAFDisableUsesDeployedState(t *testing.T) {
	net := &types.Network{
		Plan: types.NetworkConfig{
			Edge: types.NetworkEdgeConfig{
				OnDeploy: common.ActionUpdate,
				Enabled:  true,
				WAF: types.NetworkEdgeWAFConfig{
					Enabled:             false,
					RateLimitPerFiveMin: 100,
				},
			},
		},
		State: types.NetworkState{
			AWS: &types.NetworkStateAWS{
				Edge: &types.NetworkStateAWSEdge{
					WAF: &types.NetworkStateAWSWAF{
						ARN:                 "arn:waf",
						Associated:          true,
						RateLimitPerFiveMin: 100,
					},
				},
			},
		},
	}
	op := planner.Operation{
		Action:        common.ActionUpdate,
		ComponentType: common.ComponentKindNetwork,
		ComponentID:   planner.NetworkEdgeComponentID,
		Component:     net,
	}

	before, after, ok := EntryDiffForOperation(op, EntryDiffContext{Diff: &planner.DiffResult{Plan: &types.Project{}}})
	if !ok {
		t.Fatal("expected ok")
	}
	b := before.(plantypes.Network)
	a := after.(plantypes.Network)
	if !b.Edge.WAF.Enabled || a.Edge.WAF.Enabled {
		t.Fatalf("waf enabled before=%v after=%v, want true -> false", b.Edge.WAF.Enabled, a.Edge.WAF.Enabled)
	}
	if b.Edge.WAF.RateLimitPerFiveMin != 100 || a.Edge.WAF.RateLimitPerFiveMin != 100 {
		t.Fatalf("waf rate before=%d after=%d, want 100 preserved",
			b.Edge.WAF.RateLimitPerFiveMin, a.Edge.WAF.RateLimitPerFiveMin)
	}
}

func TestEntryDiffForOperation_NetworkFoundationRepairZoneCount(t *testing.T) {
	net := &types.Network{
		Plan: types.NetworkConfig{
			Foundation: types.NetworkFoundationConfig{
				Enabled:   true,
				CIDR:      plantypes.DefaultNetworkCIDR,
				ZoneCount: 3,
			},
		},
		State: types.NetworkState{
			AWS: &types.NetworkStateAWS{
				Foundation: types.NetworkStateAWSFoundation{
					VPC:     types.NetworkStateAWSVPC{CIDR: plantypes.DefaultNetworkCIDR},
					AZCount: 2,
				},
			},
		},
	}
	op := planner.Operation{
		Action:        common.ActionRepair,
		ComponentType: common.ComponentKindNetwork,
		ComponentID:   planner.NetworkFoundationRepairComponentID,
		Component:     net,
	}
	before, after, ok := EntryDiffForOperation(op, EntryDiffContext{Diff: &planner.DiffResult{}})
	if !ok {
		t.Fatal("expected ok")
	}
	b, okB := before.(plantypes.Network)
	a, okA := after.(plantypes.Network)
	if !okB || !okA {
		t.Fatalf("types before=%T after=%T", before, after)
	}
	if b.Foundation.ZoneCount != 2 || a.Foundation.ZoneCount != 3 {
		t.Fatalf("zone count before=%d after=%d", b.Foundation.ZoneCount, a.Foundation.ZoneCount)
	}
}

func TestEntryDiffForOperation_DockerHubCreate_UnconfiguredSkipped(t *testing.T) {
	op := planner.Operation{
		Action:        common.ActionCreate,
		ComponentType: common.ComponentKindCredentials,
		ComponentID:   planner.DockerHubCredentialsComponentID,
	}
	ctx := EntryDiffContext{Diff: &planner.DiffResult{
		Plan: &types.Project{
			Credentials: plantypes.Credentials{
				DockerHub: plantypes.DockerHubCredentials{OnDeploy: common.ActionCreate},
			},
		},
	}}
	if _, _, ok := EntryDiffForOperation(op, ctx); ok {
		t.Fatal("expected skip when docker_hub has on_deploy only and no username")
	}
}

func TestEntryDiffForOperation_DockerHubCreate(t *testing.T) {
	ctx := EntryDiffContext{Diff: &planner.DiffResult{
		Plan: &types.Project{
			Credentials: plantypes.Credentials{
				DockerHub: plantypes.DockerHubCredentials{
					Username: "dockeruser",
					OnDeploy: common.ActionCreate,
				},
			},
		},
	}}
	op := planner.Operation{
		Action:        common.ActionCreate,
		ComponentType: common.ComponentKindCredentials,
		ComponentID:   planner.DockerHubCredentialsComponentID,
	}
	before, after, ok := EntryDiffForOperation(op, ctx)
	if !ok || before != nil {
		t.Fatalf("create before=%v ok=%v", before, ok)
	}
	dh, okDH := after.(plantypes.DockerHubCredentials)
	if !okDH || dh.Username != "dockeruser" || dh.OnDeploy != common.ActionCreate {
		t.Fatalf("after=%+v ok=%v", after, okDH)
	}
}

func TestEntryDiffForOperation_EndpointUpdateSkipped(t *testing.T) {
	op := planner.Operation{
		Action:        common.ActionUpdate,
		ComponentType: common.ComponentKindEndpoint,
		Component: types.Endpoint{
			ID:       "ept-test0001",
			OnDeploy: common.ActionUpdate,
			Plan:     types.EndpointConfig{Name: "public", ServiceID: "srv-1"},
		},
	}
	_, _, ok := EntryDiffForOperation(op, EntryDiffContext{Diff: &planner.DiffResult{}})
	if ok {
		t.Fatal("endpoint UPDATE has no recoverable before state")
	}
}

func TestEntryDiffForOperation_ServiceUpdate_LoggingOnly(t *testing.T) {
	scaling := plantypes.ServiceScaling{MinInstances: 1, MaxInstances: 2, ConcurrencyTarget: 1.8}
	off := false
	newOp := func(rec *state.ServiceReconciledLogging, logging plantypes.ServiceLogging) planner.Operation {
		return planner.Operation{
			Action:        common.ActionUpdate,
			ComponentType: common.ComponentKindService,
			Component: types.Service{
				ID:       "srv-test0001",
				OnDeploy: common.ActionUpdate,
				Plan:     types.ServiceConfig{Name: "api", ImageID: "img-x", Scaling: scaling, Logging: logging},
				State: types.ServiceState{
					Status:            state.ServiceStatusActive,
					ReconciledLogging: rec,
					ReconciledScaling: &state.ServiceReconciledScaling{MinInstances: 1, MaxInstances: 2, ConcurrencyTarget: 1.8},
				},
			},
		}
	}
	ctx := EntryDiffContext{Diff: &planner.DiffResult{}}

	t.Run("disable shows reconciled vs planned logging", func(t *testing.T) {
		op := newOp(
			&state.ServiceReconciledLogging{UsageEnabled: true, UsageRetentionDays: 7},
			plantypes.ServiceLogging{Usage: plantypes.UsageLogging{Enabled: &off, RetentionDays: 7}},
		)
		before, after, ok := EntryDiffForOperation(op, ctx)
		if !ok {
			t.Fatal("expected a diff for a logging-only change")
		}
		b, a := before.(plantypes.Service), after.(plantypes.Service)
		if !b.Logging.Usage.IsEnabled() || a.Logging.Usage.IsEnabled() {
			t.Fatalf("before=%+v after=%+v, want enabled -> disabled", b.Logging.Usage, a.Logging.Usage)
		}
	})

	t.Run("retention change shows both values", func(t *testing.T) {
		op := newOp(
			&state.ServiceReconciledLogging{UsageEnabled: true, UsageRetentionDays: 7},
			plantypes.ServiceLogging{Usage: plantypes.UsageLogging{RetentionDays: 30}},
		)
		before, after, ok := EntryDiffForOperation(op, ctx)
		if !ok {
			t.Fatal("expected a diff")
		}
		if got := before.(plantypes.Service).Logging.Usage.RetentionDays; got != 7 {
			t.Fatalf("before retention = %d, want 7", got)
		}
		if got := after.(plantypes.Service).Logging.Usage.RetentionDays; got != 30 {
			t.Fatalf("after retention = %d, want 30", got)
		}
	})

	t.Run("service predating usage logging shows it turning on", func(t *testing.T) {
		before, after, ok := EntryDiffForOperation(newOp(nil, plantypes.ServiceLogging{}), ctx)
		if !ok {
			t.Fatal("expected a diff")
		}
		if before.(plantypes.Service).Logging.Usage.IsEnabled() || !after.(plantypes.Service).Logging.Usage.IsEnabled() {
			t.Fatalf("before=%+v after=%+v, want disabled -> enabled", before, after)
		}
	})

	t.Run("matching record has no diff", func(t *testing.T) {
		op := newOp(&state.ServiceReconciledLogging{UsageEnabled: true, UsageRetentionDays: 7}, plantypes.ServiceLogging{})
		if _, _, ok := EntryDiffForOperation(op, ctx); ok {
			t.Fatal("expected no diff")
		}
	})
}
