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

package aws

import (
	"testing"

	"lvx-deploy/internal/types/state"
)

func TestClaimSetsFromState(t *testing.T) {
	sp := state.Project{
		Services:  []state.Service{{Component: state.ComponentID("srv-1")}},
		Endpoints: []state.Endpoint{{Component: state.ComponentID("ept-1")}},
		Images: []state.Image{{
			Component: state.ComponentID("img-1"),
			Status:    state.ImageStatusReady,
			Build: state.ImageBuild{
				Destination: state.ImageDestination{AMIID: "ami-1"},
			},
		}, {
			Component: state.ComponentID("img-building"),
			Status:    state.ImageStatusBuilding,
		}},
		Models: []state.Model{
			{Component: state.ComponentID("mdl-1"), Status: state.ModelStatusReady},
			{Component: state.ComponentID("mdl-staging"), Status: state.ModelStatusStaging},
		},
		Network: state.Network{
			AWS: &state.NetworkAWS{
				Edge: state.NetworkAWSEdge{
					Certificates: []state.NetworkCertificate{{
						Hostname: "api.example.com",
						ARN:      "arn:aws:acm:us-west-2:1:certificate/claimed",
					}},
				},
			},
		},
	}

	got := ClaimSetsFromState(sp)
	if len(got.ServiceIDs) != 1 || got.ServiceIDs[0] != "srv-1" {
		t.Fatalf("ServiceIDs=%v", got.ServiceIDs)
	}
	if len(got.EndpointIDs) != 1 || got.EndpointIDs[0] != "ept-1" {
		t.Fatalf("EndpointIDs=%v", got.EndpointIDs)
	}
	if len(got.ImageIDs) != 3 {
		t.Fatalf("ImageIDs=%v", got.ImageIDs)
	}
	if len(got.ImageTaskIDs) != 1 || got.ImageTaskIDs[0] != "img-building" {
		t.Fatalf("ImageTaskIDs=%v", got.ImageTaskIDs)
	}
	if len(got.ModelIDs) != 2 {
		t.Fatalf("ModelIDs=%v", got.ModelIDs)
	}
	if len(got.ModelTaskIDs) != 1 || got.ModelTaskIDs[0] != "mdl-staging" {
		t.Fatalf("ModelTaskIDs=%v", got.ModelTaskIDs)
	}
	if len(got.ReadyModelIDs) != 1 || got.ReadyModelIDs[0] != "mdl-1" {
		t.Fatalf("ReadyModelIDs=%v", got.ReadyModelIDs)
	}
	if len(got.CertificateARNs) != 1 || got.CertificateARNs[0] != "arn:aws:acm:us-west-2:1:certificate/claimed" {
		t.Fatalf("CertificateARNs=%v", got.CertificateARNs)
	}
}
