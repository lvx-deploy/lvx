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

package repository

import (
	plantypes "lvx-deploy/internal/types/plan"
	"strings"
	"testing"
)

func TestValidateAWSPlan(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		plan    plantypes.Project
		wantErr string
	}{
		{
			name:    "missing project id",
			plan:    plantypes.Project{Provider: plantypes.Provider{AWS: &plantypes.ProviderAWS{Region: "us-west-1"}}},
			wantErr: "not initialized",
		},
		{
			name:    "missing aws provider",
			plan:    plantypes.Project{ID: "prj-1"},
			wantErr: "no AWS region",
		},
		{
			name:    "missing region",
			plan:    plantypes.Project{ID: "prj-1", Provider: plantypes.Provider{AWS: &plantypes.ProviderAWS{}}},
			wantErr: "no AWS region",
		},
		{
			name: "invalid region format",
			plan: plantypes.Project{
				ID: "prj-1",
				Provider: plantypes.Provider{
					AWS: &plantypes.ProviderAWS{Region: "not-a-region"},
				},
			},
			wantErr: "invalid AWS region",
		},
		{
			name: "unrecognized region id",
			plan: plantypes.Project{
				ID: "prj-1",
				Provider: plantypes.Provider{
					AWS: &plantypes.ProviderAWS{Region: "us-west-2222"},
				},
			},
			wantErr: "unrecognized AWS region",
		},
		{
			name: "ok",
			plan: plantypes.Project{
				ID: "prj-1",
				Provider: plantypes.Provider{
					AWS: &plantypes.ProviderAWS{Region: "us-west-1", Profile: "dev"},
				},
			},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			err := ValidateAWSPlan(tc.plan)
			if tc.wantErr == "" {
				if err != nil {
					t.Fatalf("unexpected error: %v", err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
				t.Fatalf("expected error containing %q, got %v", tc.wantErr, err)
			}
		})
	}
}

func TestReadBothProjectsForAWS_NoPlan(t *testing.T) {
	repo := NewWithPaths("/nonexistent/plan.yaml", "/nonexistent/state.yaml")
	_, _, err := ReadBothProjectsForAWS(repo)
	if err == nil || !strings.Contains(err.Error(), "lvx project init") {
		t.Fatalf("expected init hint, got %v", err)
	}
}
