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
	"time"

	"lvx-deploy/internal/types"
)

func TestBuildServiceAuthManifests_PublicRateLimitPerMin(t *testing.T) {
	project := types.Project{
		Services: []types.Service{{ID: "srv-1"}},
		Endpoints: []types.Endpoint{{
			ID: "ept-1",
			Plan: types.EndpointConfig{
				ServiceID:             "srv-1",
				RequireAuth:           new(false),
				PublicRateLimitPerMin: 15,
			},
		}},
	}
	rule := BuildServiceAuthManifests(project, time.Now().UTC())["srv-1"].Endpoints[0]
	if rule.RequireAuth {
		t.Fatal("expected public endpoint")
	}
	if rule.PublicRateLimitPerMin != 15 {
		t.Fatalf("public_rate_limit_per_min = %d", rule.PublicRateLimitPerMin)
	}
}
