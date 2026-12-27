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
	"testing"

	"lvx-deploy/internal/types"
	"lvx-deploy/internal/types/state"
)

func TestDeriveEndpointBaseURL_FromHostnameWhenPersistedURLEmpty(t *testing.T) {
	got := DeriveEndpointBaseURL(types.Endpoint{
		Plan: types.EndpointConfig{Hostname: "api.example.com", PathPrefix: "/"},
		State: state.Endpoint{
			AWS: &state.EndpointAWS{
				Hostname: "api.example.com",
				URL:      "",
			},
		},
	})
	if got != "https://api.example.com" {
		t.Fatalf("got %q", got)
	}
}

func TestDeriveEndpointBaseURL_PrefersPersistedURL(t *testing.T) {
	got := DeriveEndpointBaseURL(types.Endpoint{
		Plan: types.EndpointConfig{Hostname: "api.example.com"},
		State: state.Endpoint{
			AWS: &state.EndpointAWS{URL: "https://api.example.com/custom"},
		},
	})
	if got != "https://api.example.com/custom" {
		t.Fatalf("got %q", got)
	}
}

func TestDeriveEndpointBaseURLNormalizesPathBoundaries(t *testing.T) {
	for _, tc := range []struct{ hostname, prefix, want string }{
		{"api.example.com", " //nested/v1/// ", "https://api.example.com/nested/v1"},
		{"", "///", "http://alb.example.com"},
		{"", "nested/v1/", "http://alb.example.com/nested/v1"},
	} {
		got := DeriveEndpointBaseURL(types.Endpoint{
			State: state.Endpoint{AWS: &state.EndpointAWS{
				Hostname: tc.hostname, TargetHostname: "alb.example.com", PathPrefix: tc.prefix,
			}},
		})
		if got != tc.want {
			t.Errorf("prefix %q: got %q, want %q", tc.prefix, got, tc.want)
		}
	}
}
