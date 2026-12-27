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

package service

import (
	"context"
	"fmt"
	"strings"

	"lvx-deploy/internal/flags"
	"lvx-deploy/internal/inferencepolicy"
	"lvx-deploy/internal/instance"
	"lvx-deploy/internal/repository"
	"lvx-deploy/internal/types"
)

type updater struct{}

func (u *updater) UpdateComponent(ctx context.Context, component *types.Service, editOpts *ServiceEditOptions) (*types.Service, error) {
	srv := *component

	if editOpts.Name != nil {
		srv.Plan.Name = *editOpts.Name
	}
	if editOpts.Desc != nil {
		srv.Plan.Desc = *editOpts.Desc
	}
	if editOpts.MinInstances != nil {
		srv.Plan.Scaling.MinInstances = *editOpts.MinInstances
	}
	if editOpts.MaxInstances != nil {
		srv.Plan.Scaling.MaxInstances = *editOpts.MaxInstances
	}
	if editOpts.MinInstances != nil || editOpts.MaxInstances != nil {
		if srv.Plan.Scaling.MinInstances > srv.Plan.Scaling.MaxInstances {
			return nil, fmt.Errorf("--%s (%d) cannot exceed --%s (%d)",
				flags.ServiceMinInstances, srv.Plan.Scaling.MinInstances,
				flags.ServiceMaxInstances, srv.Plan.Scaling.MaxInstances,
			)
		}
	}
	if editOpts.ConcurrencyTarget != nil {
		srv.Plan.Scaling.ConcurrencyTarget = *editOpts.ConcurrencyTarget
	}
	if editOpts.MinInstances != nil || editOpts.MaxInstances != nil || editOpts.ConcurrencyTarget != nil {
		srv.Plan.Scaling.ConcurrencyTarget = srv.Plan.Scaling.EffectiveConcurrencyTarget()
	}
	if srv.Plan.Scaling.MinInstances == 0 && srv.Plan.Scaling.MaxInstances > 0 {
		return nil, fmt.Errorf("concurrency autoscaling requires a positive minimum instance count")
	}

	if editOpts.UsageLogging != nil {
		enabled := *editOpts.UsageLogging
		srv.Plan.Logging.Usage.Enabled = &enabled
	}
	if editOpts.UsageLogRetention != nil {
		srv.Plan.Logging.Usage.RetentionDays = *editOpts.UsageLogRetention
	}

	var fleetChoice *instance.Choice

	if editOpts.InstanceTypeSet {
		project, err := loadMergedProject()
		if err != nil {
			return nil, err
		}
		choice, err := instance.ResolveService(ctx, project, editOpts.InstanceType)
		if err != nil {
			return nil, err
		}
		editOpts.instanceOfferings = choice.Offerings
		if serviceDeployed(srv) {
			if choice.Type != strings.TrimSpace(srv.Plan.InstanceType) {
				return nil, fmt.Errorf("%s", deployedInstanceTypeChangeMsg)
			}
		} else {
			editOpts.instanceJumpSection = choice.Jump
			editOpts.instanceJumpSkip = choice.JumpSkip
			srv.Plan.InstanceType = choice.Type
			srv.Plan.GPU = choice.GPU
			srv.Plan.Architecture = choice.Architecture
			srv.Plan.Accelerator = choice.Accelerator
			fleetChoice = &choice
		}
	}

	if editOpts.ImageSet {
		if serviceDeployed(srv) {
			return nil, fmt.Errorf(
				"service image cannot be changed after deploy; delete and re-add to change it",
			)
		}

		project, err := loadMergedProject()
		if err != nil {
			return nil, err
		}

		img, err := findImageByRef(project, editOpts.Image)
		if err != nil {
			return nil, err
		}
		if img == nil {
			return nil, fmt.Errorf("image with ID, name, or prefix %q not found in project images (use 'lvx image add' first)", editOpts.Image)
		}
		srv.Plan.ImageID = img.ID
	}

	if editOpts.ImageSet || fleetChoice != nil {
		project, err := loadMergedProject()
		if err != nil {
			return nil, err
		}
		img, err := findImageByRef(project, srv.Plan.ImageID)
		if err != nil {
			return nil, err
		}
		if img == nil {
			return nil, fmt.Errorf("image with ID, name, or prefix %q not found in project images (use `lvx image add` first)", srv.Plan.ImageID)
		}
		choice := fleetChoice
		if choice == nil {
			resolved, err := fleetChoiceFromPlan(ctx, project, srv.Plan.InstanceType, srv.Plan.GPU)
			if err != nil {
				return nil, err
			}
			choice = &resolved
		}
		if err := validateFleetInstanceForImage(
			ctx,
			img,
			*choice,
			inferencepolicy.ActionUpdate,
			serviceInstancePolicyComponent(srv.Plan.Name, srv.ID, ""),
			serviceEditInstanceCorrection(srv.ID),
		); err != nil {
			return nil, err
		}
		srv.Plan.Architecture = choice.Architecture
		srv.Plan.Accelerator = choice.Accelerator
	}

	return &srv, nil
}

func (u *updater) ValidateCanUpdate(project types.Project, srv *types.Service, excludeID string) error {
	if srv.Plan.Name == "" {
		return nil
	}
	for _, existing := range project.Services {
		if existing.ID != excludeID && existing.Plan.Name == srv.Plan.Name {
			return fmt.Errorf("a service named %q already exists", srv.Plan.Name)
		}
	}
	return nil
}

func loadMergedProject() (*types.Project, error) {
	repo := repository.New()
	statePrj, planPrj, err := repo.ReadBothProjects()
	if err != nil {
		return nil, err
	}
	project, err := repository.MergeProjects(planPrj, statePrj)
	if err != nil {
		return nil, err
	}
	return &project, nil
}

func serviceDeployed(srv types.Service) bool {
	return srv.State.Status != ""
}
