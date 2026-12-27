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

package deploy

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	"lvx-deploy/internal/deploy/render"
	"lvx-deploy/internal/repository"
	"lvx-deploy/internal/types"
	"lvx-deploy/internal/types/common"
	"lvx-deploy/internal/types/plan"
	"lvx-deploy/internal/types/state"
)

// Reuse the disk-backed key/auth fixture and provider lifecycle events. This fake
// records cloud boundaries, not renderer lines or individual journal steps.
type mixedOrderProvider struct {
	keyAuthReconcileProvider
	calls      []string
	manifests  []common.ServiceAuthManifest
	failSyncAt int
	syncErr    error
}

func (p *mixedOrderProvider) DeleteKey(ctx context.Context, key types.Key, observer KeyDeployStepObserver) error {
	p.calls = append(p.calls, "delete:"+key.ID)
	return p.keyAuthReconcileProvider.DeleteKey(ctx, key, observer)
}

func (p *mixedOrderProvider) RotateKey(ctx context.Context, key types.Key, observer KeyDeployStepObserver) (*KeyDeployment, error) {
	p.calls = append(p.calls, "rotate:"+key.ID)
	return p.keyAuthReconcileProvider.RotateKey(ctx, key, observer)
}

func (p *mixedOrderProvider) SyncServiceAuthManifests(ctx context.Context, bucket string, manifests map[string]common.ServiceAuthManifest) error {
	p.manifests = append(p.manifests, manifests["srv-1"])
	p.calls = append(p.calls, fmt.Sprintf("auth:%d", len(p.manifests)))
	if len(p.manifests) == p.failSyncAt {
		return p.syncErr
	}
	return p.keyAuthReconcileProvider.SyncServiceAuthManifests(ctx, bucket, manifests)
}

func (p *mixedOrderProvider) ServiceDeployer(service types.Service) ServiceDeployer {
	return mixedOrderServiceDeployer{provider: p, service: service}
}

type mixedOrderServiceDeployer struct {
	provider *mixedOrderProvider
	service  types.Service
}

func (d mixedOrderServiceDeployer) Deploy(context.Context, *NetworkDeployment) (*ServiceDeployment, error) {
	d.provider.calls = append(d.provider.calls, "deploy:"+d.service.ID)
	// The fixture updates an already-active service without a bootstrap watch.
	return &ServiceDeployment{
		Provider: "aws", ServiceID: d.service.ID, Region: "us-west-2",
		Resources: map[string]string{types.ResourceKeyServiceTG: "arn:target-group:api"},
	}, nil
}

func (mixedOrderServiceDeployer) Delete(context.Context, *ServiceDeployment) error {
	return errors.New("unexpected service delete in mixed-order fixture")
}

func (p *mixedOrderProvider) EndpointDeployer(endpoint types.Endpoint, _ types.Service) EndpointDeployer {
	return mixedOrderEndpointDeployer{provider: p, endpoint: endpoint}
}

type mixedOrderEndpointDeployer struct {
	provider *mixedOrderProvider
	endpoint types.Endpoint
}

func (d mixedOrderEndpointDeployer) Delete(context.Context, *EndpointDeployment) error {
	d.provider.calls = append(d.provider.calls, "delete:"+d.endpoint.ID)
	return nil
}

func (d mixedOrderEndpointDeployer) Deploy(context.Context, *NetworkDeployment) (*EndpointDeployment, error) {
	d.provider.calls = append(d.provider.calls, "deploy:"+d.endpoint.ID)
	return &EndpointDeployment{
		EndpointID: d.endpoint.ID, Status: state.EndpointStatusActive,
		ListenerARN: testListenerNew, ListenerRuleARN: "arn:rule:" + d.endpoint.ID,
		TargetGroupARN: "arn:target-group:api", TargetHostname: testALBNewDNS,
		PathPrefix: d.endpoint.Plan.PathPrefix, URL: "http://" + testALBNewDNS + d.endpoint.Plan.PathPrefix,
	}, nil
}

func (p *mixedOrderProvider) DeleteModel(ctx context.Context, model state.Model, bucket string, observer ModelDeleteStepObserver) error {
	p.calls = append(p.calls, "delete:"+model.ID)
	return (&recordingDeleteProvider{}).DeleteModel(ctx, model, bucket, observer)
}

func mixedOrderOrchestrator(t *testing.T, provider *mixedOrderProvider, capacity int) *Orchestrator {
	t.Helper()
	t.Chdir(t.TempDir())
	repo := repository.New()
	writeKeyAuthReconcileFixture(t, repo, common.ActionRotate)
	observed, desired, err := repo.ReadBothProjects()
	if err != nil {
		t.Fatal(err)
	}
	desired.Network.Edge.Enabled = true
	enabled := true
	desired.Network.Foundation.Enabled = &enabled
	observed.Network = state.Network{Status: state.NetworkStatusReady, AWS: &state.NetworkAWS{
		Foundation: state.NetworkAWSFoundation{
			Readiness: state.NetworkFoundationReadiness{PublicRouting: state.PublicRoutingReady},
			VPC:       state.NetworkVPC{ID: "vpc-ready", CIDR: desired.Network.Foundation.Cidr},
			IGW:       state.NetworkIGW{ID: "igw-ready"},
			AZCount:   2,
			Subnets: []state.NetworkSubnet{
				{ID: "subnet-a", Public: true}, {ID: "subnet-b", Public: true},
			},
			RouteTables: []state.NetworkRouteTable{{ID: "rtb-ready", Public: true}},
		},
		Edge: state.NetworkAWSEdge{
			LoadBalancer: &state.NetworkLoadBalancer{ARN: "arn:alb:api", DNSName: testALBNewDNS},
			Listeners:    []state.NetworkListener{{ARN: testListenerNew, Port: 80, Protocol: "HTTP"}},
		},
	}}
	desired.Images[0] = supportedImage("img-1", "")
	observed.Images[0].Build.Destination.Fingerprint = desired.Images[0].Resolved.Fingerprint
	observed.Images[0].Build.Destination.AMIID = "ami-ready"
	desired.Services[0].OnDeploy = common.ActionUpdate
	desired.Services[0].Scaling = plan.ServiceScaling{MinInstances: capacity, MaxInstances: capacity}
	desired.Services[0].Architecture = "x86_64"
	desired.Services[0].Accelerator = plan.ImageAcceleratorNVIDIA
	desired.Services[0].GPU = qualifiedPolicyGPU()
	// A logging-retention change is an in-place update with no new instances.
	desired.Services[0].Logging.Usage.RetentionDays = 14
	observed.Services[0].AWS.DeployJournal = &state.AWSDeployJournal{Resources: map[string]state.AWSDeployResource{
		types.ResourceKeyServiceTG: {ARN: "arn:target-group:api"},
	}}
	observed.Endpoints[0].AWS = &state.EndpointAWS{
		URL: "http://" + testALBNewDNS + "/", PathPrefix: "/",
		ListenerARN: testListenerNew, ListenerRuleARN: "arn:rule:ept-1",
		TargetHostname: testALBNewDNS, TargetGroupARN: "arn:target-group:api",
	}
	desired.Endpoints = append(desired.Endpoints,
		plan.Endpoint{Component: plan.Component{ID: "ept-old", OnDeploy: common.ActionDelete}, ServiceID: "srv-1", PathPrefix: "/old"},
		plan.Endpoint{Component: plan.Component{ID: "ept-new", OnDeploy: common.ActionCreate}, ServiceID: "srv-1", PathPrefix: "/new"},
	)
	observed.Endpoints = append(observed.Endpoints, state.Endpoint{
		Component: state.ComponentID("ept-old"), Status: state.EndpointStatusActive,
		AWS: &state.EndpointAWS{ListenerARN: testListenerNew, ListenerRuleARN: "arn:rule:ept-old"},
	})
	desired.Keys = append(desired.Keys, plan.Key{
		Component: plan.Component{ID: "key-old", OnDeploy: common.ActionDelete}, EndpointID: "ept-old",
	})
	observed.Keys = append(observed.Keys, state.Key{
		Component: state.ComponentID("key-old"), Status: state.KeyStatusActive,
		AWS: &state.KeyAWS{SecretARN: "arn:secret:key-old", SecretRevision: 1},
	})
	desired.Models = append(desired.Models, plan.Model{Component: plan.Component{ID: "mdl-old", OnDeploy: common.ActionDelete}})
	observed.Models = append(observed.Models, state.Model{Component: state.ComponentID("mdl-old"), Status: state.ModelStatusReady})
	if err := repo.WritePlan(desired); err != nil {
		t.Fatal(err)
	}
	if err := repo.WriteState(observed); err != nil {
		t.Fatal(err)
	}
	return readKeyAuthReconcileOrchestrator(t, repo, provider)
}

func assertMixedOrderBefore(t *testing.T, calls []string, before, after string) {
	t.Helper()
	i, j := slices.Index(calls, before), slices.Index(calls, after)
	if i < 0 || j < 0 || i >= j {
		t.Fatalf("want %s before %s; trace: %v", before, after, calls)
	}
}

func assertMixedOrderManifest(t *testing.T, manifest common.ServiceAuthManifest, revision int64) {
	t.Helper()
	var endpoints []string
	var keys []common.KeyAuthEntry
	for _, endpoint := range manifest.Endpoints {
		endpoints = append(endpoints, endpoint.EndpointID)
		keys = append(keys, endpoint.Keys...)
	}
	slices.Sort(endpoints)
	if !slices.Equal(endpoints, []string{"ept-1", "ept-new"}) || len(keys) != 1 || keys[0].KeyID != "key-1" || keys[0].SecretRevision != revision {
		t.Fatalf("manifest must exclude deleted routes/keys and contain key-1 revision %d: %+v", revision, manifest)
	}
}

func TestDeployPlan_MixedOperationsAuthBarriers(t *testing.T) {
	provider := &mixedOrderProvider{}
	o := mixedOrderOrchestrator(t, provider, 1)
	var planned []string
	for _, op := range o.ExecutionPlan.Operations {
		planned = append(planned, string(op.Action)+":"+op.ComponentID)
	}
	if err := o.DeployPlan(context.Background()); err != nil {
		t.Fatal(err)
	}
	t.Logf("planner operations: %v; provider trace: %v", planned, provider.calls)
	for _, pair := range [][2]string{
		{"delete:key-old", "delete:ept-old"},
		{"delete:ept-old", "auth:1"},
		{"auth:1", "deploy:srv-1"},
		{"deploy:srv-1", "deploy:ept-new"},
		{"deploy:ept-new", "rotate:key-1"},
		{"rotate:key-1", "auth:2"},
	} {
		assertMixedOrderBefore(t, provider.calls, pair[0], pair[1])
	}
	// Characterize D1's current interleaving, not a mandatory future scheduler:
	// Phase 6.1 must review this observation before deliberately changing order.
	assertMixedOrderBefore(t, provider.calls, "deploy:srv-1", "delete:mdl-old")
	assertMixedOrderBefore(t, provider.calls, "delete:mdl-old", "deploy:ept-new")
	if len(provider.calls) != 8 || len(provider.manifests) != 2 || provider.rotateCalls != 1 || provider.deleteCalls != 1 {
		t.Fatalf("unexpected duplicate/missing work: trace %v", provider.calls)
	}
	assertMixedOrderManifest(t, provider.manifests[0], 1)
	assertMixedOrderManifest(t, provider.manifests[1], 2)

	// Reload real temporary files: completed mutations must leave no pending work.
	settled := readKeyAuthReconcileOrchestrator(t, repository.New(), provider)
	if len(settled.ExecutionPlan.Operations) != 0 {
		t.Fatalf("mixed deploy did not settle: %+v", settled.ExecutionPlan.Operations)
	}
}

func TestDeployPlan_EndpointCurlDuringKeyRotationDependsOnServiceCapacity(t *testing.T) {
	for _, test := range []struct {
		name     string
		capacity int
		wantCurl int
	}{
		{name: "scale to zero", capacity: 0, wantCurl: 0},
		{name: "running service", capacity: 1, wantCurl: 2},
	} {
		t.Run(test.name, func(t *testing.T) {
			provider := &mixedOrderProvider{}
			o := mixedOrderOrchestrator(t, provider, test.capacity)
			var output bytes.Buffer
			o.SetRenderer(render.NewRendererWithWriter(&output).WithLiveFooter(false))

			if err := o.DeployPlan(context.Background()); err != nil {
				t.Fatal(err)
			}
			out := output.String()
			if !strings.Contains(out, "\nlvx_rotate\n") || !strings.Contains(out, "API URL: http://"+testALBNewDNS+"/new/v1/chat/completions") {
				t.Fatalf("missing rotated token or deployed endpoint URL:\n%s", out)
			}
			if got := strings.Count(out, "curl -N "); got != test.wantCurl {
				t.Fatalf("got %d curl examples, want %d:\n%s", got, test.wantCurl, out)
			}
		})
	}
}

func TestDeployPlan_MixedOperationsStopAtAuthBarrier(t *testing.T) {
	for _, attempt := range []int{1, 2} {
		t.Run(fmt.Sprintf("sync-%d", attempt), func(t *testing.T) {
			cause := errors.New("injected mixed-operation auth sync failure")
			provider := &mixedOrderProvider{failSyncAt: attempt, syncErr: cause}
			o := mixedOrderOrchestrator(t, provider, 1)
			if err := o.DeployPlan(context.Background()); !errors.Is(err, cause) {
				t.Fatalf("deploy error = %v, want %v", err, cause)
			}
			if len(provider.manifests) != attempt {
				t.Fatalf("unexpected sync attempts: %v", provider.calls)
			}
			assertMixedOrderBefore(t, provider.calls, "delete:key-old", "delete:ept-old")
			assertMixedOrderBefore(t, provider.calls, "delete:ept-old", "auth:1")
			if attempt == 1 {
				for _, forbidden := range []string{"deploy:srv-1", "delete:mdl-old", "deploy:ept-new", "rotate:key-1"} {
					if slices.Contains(provider.calls, forbidden) {
						t.Fatalf("work crossed failed pre-service auth barrier: %v", provider.calls)
					}
				}
			} else {
				assertMixedOrderBefore(t, provider.calls, "rotate:key-1", "auth:2")
				assertKeyMutationPersisted(t, repository.New(), common.ActionRotate, 2)
				retry := readKeyAuthReconcileOrchestrator(t, repository.New(), provider)
				if !retry.ExecutionPlan.NeedsAuthManifestSync() || len(retry.ExecutionPlan.Operations) != 1 {
					t.Fatalf("retry must reconcile auth only: %+v", retry.ExecutionPlan.Operations)
				}
			}
		})
	}
}
