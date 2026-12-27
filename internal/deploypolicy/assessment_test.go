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

package deploypolicy

import (
	"testing"

	"lvx-deploy/internal/credentials"
	"lvx-deploy/internal/ec2quota"
	"lvx-deploy/internal/planner"
	"lvx-deploy/internal/types"
	"lvx-deploy/internal/types/common"
	"lvx-deploy/internal/types/plan"
)

func TestAssessWithoutPresentation(t *testing.T) {
	disabled := &types.Network{Plan: types.NetworkConfig{Foundation: types.NetworkFoundationConfig{CIDR: plan.DefaultNetworkCIDR, ZoneCount: plan.DefaultNetworkZoneCount}}}
	cases := []struct {
		name string
		diff *planner.DiffResult
		code Code
	}{
		{"service edge", &planner.DiffResult{Plan: &types.Project{Network: disabled}, Services: planner.ServiceDiff{ToCreate: []types.Service{{ID: "srv-1"}}}}, EdgeMissing},
		{"image foundation", &planner.DiffResult{Plan: &types.Project{Network: disabled}, Images: planner.ImageDiff{ToBuild: []plan.Image{{Component: plan.ComponentID("img-1")}}}}, FoundationMissing},
		{"foundation delete", &planner.DiffResult{Plan: &types.Project{Network: &types.Network{Plan: types.NetworkConfig{Foundation: types.NetworkFoundationConfig{OnDeploy: common.ActionDelete}}}}, Images: planner.ImageDiff{ToBuild: []plan.Image{{}}}}, FoundationDeleting},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			result := Assess(test.diff, nil)
			if len(result.Blockers) != 1 || result.Blockers[0].Code != test.code {
				t.Fatalf("assessment=%+v", result)
			}
		})
	}
	quotas := []ec2quota.FamilyResult{{Short: false}, {Short: true, Needed: 12}}
	result := Assess(nil, quotas)
	if len(result.Blockers) != 1 || result.Blockers[0].Code != QuotaShortfall || result.Blockers[0].Quota.Needed != 12 {
		t.Fatalf("quota facts=%+v", result)
	}
	result = Assess(&planner.DiffResult{Project: planner.ProjectDiff{DeletePending: true, SuppressedForwardWork: true}}, nil)
	if len(result.Blockers) != 0 || result.Warnings[0].Code != ProjectForwardSuppressed {
		t.Fatalf("delete suppression=%+v", result)
	}
}

func TestCredentialWarningsUseExplicitPresence(t *testing.T) {
	diff := &planner.DiffResult{Plan: &types.Project{}, Images: planner.ImageDiff{ToBuild: []plan.Image{{}}}}
	diff.Plan.Credentials.DockerHub.Username = "operator"
	missing := Assess(diff, nil, credentials.AvailableTokens{})
	found := false
	for _, issue := range missing.Warnings {
		if issue.Code == DockerHubTokenMissing {
			found = true
		}
	}
	if !found {
		t.Fatal("missing credential-presence warning")
	}
	available := Assess(diff, nil, credentials.AvailableTokens{DockerHub: true})
	for _, issue := range available.Warnings {
		if issue.Code == DockerHubTokenMissing {
			t.Fatal("available token reported missing")
		}
	}
}
