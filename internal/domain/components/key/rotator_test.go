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

package key

import (
	"lvx-deploy/internal/types"
	"lvx-deploy/internal/types/common"
	"lvx-deploy/internal/types/state"
	"testing"
)

func TestValidateCanRotate(t *testing.T) {
	activeEndpoint := types.Endpoint{
		ID:   "ept-1",
		Plan: types.EndpointConfig{Name: "api"},
		State: state.Endpoint{
			Status: state.EndpointStatusActive,
		},
	}

	tests := []struct {
		name    string
		key     types.Key
		project types.Project
		wantErr bool
	}{
		{
			name: "active deployed key",
			key: types.Key{
				Plan: types.KeyConfig{Name: "prod", EndpointID: "ept-1"},
				State: state.Key{
					Status: state.KeyStatusActive,
					AWS:    &state.KeyAWS{SecretARN: "arn:secret"},
				},
			},
			project: types.Project{Endpoints: []types.Endpoint{activeEndpoint}},
		},
		{
			name: "not deployed",
			key: types.Key{
				Plan: types.KeyConfig{Name: "prod", EndpointID: "ept-1"},
			},
			project: types.Project{Endpoints: []types.Endpoint{activeEndpoint}},
			wantErr: true,
		},
		{
			name: "planned delete",
			key: types.Key{
				OnDeploy: common.ActionDelete,
				Plan:     types.KeyConfig{Name: "prod", EndpointID: "ept-1"},
				State: state.Key{
					Status: state.KeyStatusActive,
					AWS:    &state.KeyAWS{SecretARN: "arn:secret"},
				},
			},
			project: types.Project{Endpoints: []types.Endpoint{activeEndpoint}},
			wantErr: true,
		},
		{
			name: "inactive endpoint",
			key: types.Key{
				Plan: types.KeyConfig{Name: "prod", EndpointID: "ept-1"},
				State: state.Key{
					Status: state.KeyStatusActive,
					AWS:    &state.KeyAWS{SecretARN: "arn:secret"},
				},
			},
			project: types.Project{
				Endpoints: []types.Endpoint{{
					ID:    "ept-1",
					Plan:  types.EndpointConfig{Name: "api"},
					State: state.Endpoint{Status: state.EndpointStatusWaiting},
				}},
			},
			wantErr: true,
		},
	}

	r := &rotator{}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := r.ValidateCanRotate(tt.project, tt.key)
			if (err != nil) != tt.wantErr {
				t.Fatalf("ValidateCanRotate() error = %v, wantErr %v", err, tt.wantErr)
			}
		})
	}
}
