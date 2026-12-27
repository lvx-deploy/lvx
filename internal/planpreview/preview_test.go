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

package planpreview

import (
	"testing"

	"lvx-deploy/internal/types/plan"
)

func TestCredentialsEntry_IncludesCredentialsKey(t *testing.T) {
	creds := plan.DefaultCredentials()
	creds.DockerHub.Username = "dockeruser"
	entry := CredentialsEntry(creds)
	if entry.Credentials.DockerHub.Username != "dockeruser" {
		t.Fatalf("docker hub username = %q", entry.Credentials.DockerHub.Username)
	}
}

func TestNetworkEntry_IncludesNetworkKey(t *testing.T) {
	n := plan.DefaultNetwork(plan.DefaultNetworkCIDR, plan.DefaultNetworkZoneCount)
	entry := NetworkEntry(n)
	snip, ok := entry.(NetworkPlanSnippet)
	if !ok {
		t.Fatalf("expected NetworkPlanSnippet, got %T", entry)
	}
	if snip.Network.Foundation.Cidr == "" {
		t.Fatal("expected foundation cidr in snippet")
	}
}

func TestProjectSettingsFrom(t *testing.T) {
	p := plan.Project{
		Name: "demo",
		Desc: "test",
		Provider: plan.Provider{
			AWS: &plan.ProviderAWS{Region: "us-east-1"},
		},
	}
	got := ProjectSettingsFrom(p)
	if got.Name != "demo" || got.Description != "test" {
		t.Fatalf("unexpected settings: %+v", got)
	}
	if got.Provider.AWS == nil || got.Provider.AWS.Region != "us-east-1" {
		t.Fatalf("provider aws: %+v", got.Provider.AWS)
	}
}
