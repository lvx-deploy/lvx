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

	deploymeta "lvx-deploy/internal/deploy/deployment"
	"lvx-deploy/internal/types"
	"lvx-deploy/internal/types/state"
)

func TestVerifyService_AllowsDeployingInBootstrapRoutingMode(t *testing.T) {
	d := &Deployer{
		deployMode: deploymeta.EndpointDeployModeBootstrapRouting,
		endpoint: types.Endpoint{
			Plan: types.EndpointConfig{ServiceID: "srv-1"},
		},
		service: types.Service{
			ID: "srv-1",
			State: types.ServiceState{
				Status: state.ServiceStatusDeploying,
				DeployJournal: &state.AWSDeployJournal{
					Resources: map[string]state.AWSDeployResource{
						types.ResourceKeyServiceTG: {ARN: "arn:tg"},
					},
				},
			},
		},
		state: &EndpointDeploymentState{
			ListenerARN: "arn:listener",
		},
	}
	if err := d.verifyService(context.Background()); err != nil {
		t.Fatalf("verifyService()=%v", err)
	}
}

func TestVerifyService_AllowsErrorInBootstrapRoutingModeWhenTGPresent(t *testing.T) {
	d := &Deployer{
		deployMode: deploymeta.EndpointDeployModeBootstrapRouting,
		endpoint: types.Endpoint{
			Plan: types.EndpointConfig{ServiceID: "srv-1"},
		},
		service: types.Service{
			ID: "srv-1",
			State: types.ServiceState{
				Status: state.ServiceStatusError,
				DeployJournal: &state.AWSDeployJournal{
					Resources: map[string]state.AWSDeployResource{
						types.ResourceKeyServiceTG: {ARN: "arn:tg"},
					},
				},
			},
		},
		state: &EndpointDeploymentState{
			ListenerARN: "arn:listener",
		},
	}
	if err := d.verifyService(context.Background()); err != nil {
		t.Fatalf("verifyService()=%v", err)
	}
}

func TestVerifyService_RejectsDeployingInFullMode(t *testing.T) {
	d := &Deployer{
		endpoint: types.Endpoint{
			Plan: types.EndpointConfig{ServiceID: "srv-1"},
		},
		service: types.Service{
			ID:    "srv-1",
			State: types.ServiceState{Status: state.ServiceStatusDeploying},
		},
		state: &EndpointDeploymentState{
			ListenerARN:    "arn:listener",
			TargetGroupARN: "arn:tg",
		},
	}
	if err := d.verifyService(context.Background()); err == nil {
		t.Fatal("expected error when service is DEPLOYING in full deploy mode")
	}
}

func TestVerifyService_RejectsErrorInFullMode(t *testing.T) {
	d := &Deployer{
		endpoint: types.Endpoint{
			Plan: types.EndpointConfig{ServiceID: "srv-1"},
		},
		service: types.Service{
			ID:    "srv-1",
			State: types.ServiceState{Status: state.ServiceStatusError},
		},
		state: &EndpointDeploymentState{
			ListenerARN:    "arn:listener",
			TargetGroupARN: "arn:tg",
		},
	}
	if err := d.verifyService(context.Background()); err == nil {
		t.Fatal("expected error when service is ERROR in full deploy mode")
	}
}
