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
	"fmt"
	"lvx-deploy/internal/types"
	"lvx-deploy/internal/types/common"
	"lvx-deploy/internal/types/state"
	"strings"
)

type rotator struct{}

func (r *rotator) ValidateCanRotate(project types.Project, key types.Key) error {
	if key.OnDeploy == common.ActionDelete {
		return fmt.Errorf("key %q is planned for deletion; restore it before rotating", key.Plan.Name)
	}

	if key.State.Status != state.KeyStatusActive {
		if key.State.Status == "" {
			return fmt.Errorf("key %q has not been deployed yet; run `lvx deploy` to create it first", key.Plan.Name)
		}
		return fmt.Errorf("key %q is not ACTIVE (status: %s)", key.Plan.Name, key.State.Status)
	}

	if key.State.AWS == nil || strings.TrimSpace(key.State.AWS.SecretARN) == "" {
		return fmt.Errorf("key %q has no deployed secret; run `lvx deploy` to create it first", key.Plan.Name)
	}

	endpoint, ok := findEndpoint(project, key.Plan.EndpointID)
	if !ok {
		return fmt.Errorf("linked endpoint %q for key %q not found in project", key.Plan.EndpointID, key.Plan.Name)
	}
	if endpoint.State.Status != state.EndpointStatusActive {
		return fmt.Errorf("linked endpoint %q is not ACTIVE (status: %s)", endpoint.DisplayName(), endpoint.State.Status)
	}

	return nil
}

func findEndpoint(project types.Project, endpointID string) (types.Endpoint, bool) {
	for _, ept := range project.Endpoints {
		if ept.ID == endpointID {
			return ept, true
		}
	}
	return types.Endpoint{}, false
}
