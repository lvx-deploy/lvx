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
	"context"
	"testing"

	"lvx-deploy/internal/types"
	"lvx-deploy/internal/types/state"
)

func TestAuditEndpoint_SyncsDerivedHTTPSURL(t *testing.T) {
	d := &Deployer{
		endpoint: types.Endpoint{
			Plan: types.EndpointConfig{Hostname: "api.example.com", PathPrefix: "/"},
			State: state.Endpoint{
				AWS: &state.EndpointAWS{
					Hostname:       "api.example.com",
					TargetHostname: "alb.example.com",
					PathPrefix:     "/",
				},
			},
		},
		state: &EndpointDeploymentState{
			Hostname:        "api.example.com",
			LoadBalancerDNS: "alb.example.com",
			PathPrefix:      "/",
		},
		lookupCNAMEFn: func(context.Context, string) (string, error) {
			return "alb.example.com", nil
		},
	}
	result, err := d.auditEndpoint(context.Background())
	if err != nil {
		t.Fatalf("audit: %v", err)
	}
	want := "https://api.example.com"
	if result.Observed.URL != want {
		t.Fatalf("observed URL=%q want %q", result.Observed.URL, want)
	}
	if d.state.URL != want {
		t.Fatalf("state URL=%q want %q", d.state.URL, want)
	}
}
