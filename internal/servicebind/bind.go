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

package servicebind

import (
	"fmt"
	"strings"

	"lvx-deploy/internal/types"
	"lvx-deploy/internal/types/common"
	"lvx-deploy/internal/types/plan"
	"lvx-deploy/internal/types/state"
)

// BindServiceAssets enriches a service from its linked image build snapshot.
func BindServiceAssets(srv types.Service, assets types.ProjectAssets) (types.Service, error) {
	// Deletion uses the service's recorded cloud resources, not its launch image.
	// An earlier partial cascade may already have removed that image from the plan.
	if srv.OnDeploy == common.ActionDelete {
		return srv, nil
	}
	if srv.Plan.ImageID == "" {
		return srv, fmt.Errorf("service %q: image_id is required", srv.DisplayName())
	}

	_, stateImg, err := findImage(srv.Plan.ImageID, assets.Images, assets.StateImages)
	if err != nil {
		return srv, fmt.Errorf("service %q: %w", srv.DisplayName(), err)
	}

	fleetType := strings.TrimSpace(srv.Plan.InstanceType)
	if fleetType == "" {
		return srv, fmt.Errorf("service %q has no instance type", srv.DisplayName())
	}

	srv.BoundImage = types.BoundImageSnapshot{
		AMIID:               stateImg.Build.Destination.AMIID,
		InstanceType:        fleetType,
		ContainerPort:       stateImg.Build.Destination.ContainerPort,
		ListenPort:          stateImg.Build.Destination.ListenPort,
		ContainerHealthPath: stateImg.Build.Destination.ContainerHealthPath,
		LaunchCommand:       stateImg.Build.Destination.LaunchCommand,
	}

	return srv, nil
}

func findImage(id string, planImages []plan.Image, stateImages []state.Image) (plan.Image, state.Image, error) {
	var planImg *plan.Image
	for i := range planImages {
		if planImages[i].ID == id {
			planImg = &planImages[i]
			break
		}
	}
	if planImg == nil {
		return plan.Image{}, state.Image{}, fmt.Errorf("image %q not found in project", id)
	}
	if planImg.Resolved == nil {
		return plan.Image{}, state.Image{}, fmt.Errorf("image %q has no resolved metadata", id)
	}

	var stateImg *state.Image
	for i := range stateImages {
		if stateImages[i].ID == id {
			stateImg = &stateImages[i]
			break
		}
	}
	if stateImg == nil {
		stateImg = &state.Image{Component: state.ComponentID(id)}
	}

	return *planImg, *stateImg, nil
}
