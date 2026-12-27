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

package endpoint

import (
	"errors"
	"lvx-deploy/internal/types"
	"testing"
)

type endpointRegionProvider struct {
	fakeEndpointProvider
	regions []string
	cause   error
}

func (p *endpointRegionProvider) EndpointClients(region string) (Clients, error) {
	p.regions = append(p.regions, region)
	if p.cause != nil {
		return Clients{}, p.cause
	}
	return p.fakeEndpointProvider.EndpointClients(region)
}

func TestEndpointClientsUseTypedDependenciesAndRegion(t *testing.T) {
	acm := &fakeACMClient{}
	elb := &fakeHTTPSListenerClient{}
	p := &endpointRegionProvider{fakeEndpointProvider: fakeEndpointProvider{acm: acm, elbv2: elb}}
	d := NewDeployer(p, types.Endpoint{}, types.Service{})
	d.state.Region = "us-west-2"
	gotACM, err := d.newACMClientForRegion()
	if err != nil || gotACM != acm {
		t.Fatalf("ACM=%v err=%v", gotACM, err)
	}
	gotELB, err := d.newHTTPSListenerClientForRegion()
	if err != nil || gotELB != elb {
		t.Fatalf("ELB=%v err=%v", gotELB, err)
	}
	if len(p.regions) != 1 || p.regions[0] != "us-west-2" {
		t.Fatalf("regions=%v", p.regions)
	}
	d.state.Region = "us-east-1"
	if _, err := d.newACMClientForRegion(); err != nil {
		t.Fatal(err)
	}
	if len(p.regions) != 2 || p.regions[1] != "us-east-1" {
		t.Fatalf("regions=%v", p.regions)
	}
}

func TestEndpointClientFailuresAreExplicit(t *testing.T) {
	p := &endpointRegionProvider{}
	d := NewDeployer(p, types.Endpoint{}, types.Service{})
	if _, err := d.newACMClientForRegion(); err == nil {
		t.Fatal("missing ACM client accepted")
	}
	if _, err := d.newELBV2ClientForRegion(); err == nil {
		t.Fatal("missing rule client accepted")
	}
	cause := errors.New("region failed")
	p.cause = cause
	d.clientSet = nil
	if _, err := d.newHTTPSListenerClientForRegion(); !errors.Is(err, cause) {
		t.Fatalf("err=%v", err)
	}
}
