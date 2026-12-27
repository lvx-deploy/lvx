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
	"time"

	"lvx-deploy/internal/command"
	"lvx-deploy/internal/id"
	"lvx-deploy/internal/inferencepolicy"
	"lvx-deploy/internal/instance"
	"lvx-deploy/internal/types"
	"lvx-deploy/internal/types/common"
	"lvx-deploy/internal/types/plan"
)

type adder struct{}

func (c *adder) AddNew(ctx context.Context, addOpts *ServiceAddOptions, project *types.Project) (types.Service, error) {

	img, err := findImageByRef(project, addOpts.Image)
	if err != nil {
		return types.Service{}, err
	}
	if img == nil {
		return types.Service{}, fmt.Errorf("image with ID, name, or prefix %q not found in project images (use `lvx image add` first)", addOpts.Image)
	}
	choice, err := instance.ResolveService(ctx, project, addOpts.InstanceType)
	if err != nil {
		return types.Service{}, err
	}
	addOpts.instanceJumpSection = choice.Jump
	addOpts.instanceJumpSkip = choice.JumpSkip
	addOpts.instanceOfferings = choice.Offerings

	if err := validateFleetInstanceForImage(
		ctx,
		img,
		choice,
		inferencepolicy.ActionCreate,
		serviceInstancePolicyComponent(addOpts.Name, "", addOpts.Image),
		serviceAddInstanceCorrection(addOpts.Image),
	); err != nil {
		return types.Service{}, err
	}

	newService := types.Service{
		ID: id.NewServiceID(),
		Plan: types.ServiceConfig{
			Name:               addOpts.Name,
			Desc:               addOpts.Desc,
			ImageID:            img.ID,
			InstanceType:       choice.Type,
			GPU:                choice.GPU,
			Architecture:       choice.Architecture,
			Accelerator:        choice.Accelerator,
			TensorParallelSize: plan.DefaultTensorParallelSize,
			Scaling: plan.ServiceScaling{
				MinInstances: *addOpts.MinInstances,
				MaxInstances: *addOpts.MaxInstances,
			},
			Logging: usageLoggingForPlan(addOpts),
		},
		Meta: common.ComponentMeta{
			CreatedAt: time.Now().UTC(),
		},
	}
	if addOpts.ConcurrencyTarget != nil {
		newService.Plan.Scaling.ConcurrencyTarget = *addOpts.ConcurrencyTarget
	}
	newService.Plan.Scaling.ConcurrencyTarget = newService.Plan.Scaling.EffectiveConcurrencyTarget()

	return newService, nil
}

// usageLoggingForPlan persists explicit usage logging values for a new service,
// filling omitted flags with the documented defaults (enabled, 7 days).
func usageLoggingForPlan(opts *ServiceAddOptions) plan.ServiceLogging {
	var logging plan.ServiceLogging
	if opts.UsageLogging != nil {
		enabled := *opts.UsageLogging
		logging.Usage.Enabled = &enabled
	}
	if opts.UsageLogRetention != nil {
		logging.Usage.RetentionDays = *opts.UsageLogRetention
	}
	return plan.EffectiveServiceLogging(logging)
}

func (c *adder) ValidateCanAdd(project types.Project, srv types.Service) error {
	if srv.Plan.Name == "" {
		return nil
	}
	for _, existing := range project.Services {
		if existing.Plan.Name == srv.Plan.Name {
			return fmt.Errorf("a service named %q already exists", srv.Plan.Name)
		}
	}
	return nil
}

func findImageByRef(project *types.Project, ref string) (*plan.Image, error) {
	return command.ResolveComponentRef(
		project.Assets.Images,
		ref,
		func(img plan.Image) string { return img.ID },
		func(img plan.Image) string { return img.Name },
		"image",
	)
}
