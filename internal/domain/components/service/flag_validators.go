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
	"math"

	"lvx-deploy/internal/command"
	"lvx-deploy/internal/defaults"
	"lvx-deploy/internal/flags"
	"lvx-deploy/internal/instance"
	"lvx-deploy/internal/types"
	"lvx-deploy/internal/validation"
)

type flagValidator struct{}

var _ command.PlanAwareFlagValidator[*ServiceAddOptions, *ServiceEditOptions] = (*flagValidator)(nil)

func (v *flagValidator) ValidateAddFlags(ctx context.Context, opts *ServiceAddOptions) []string {
	addOpts := opts
	var errs []string

	if addOpts.Name != "" {
		applied, err := command.ApplyPreparedName(ctx, "service", addOpts.Name, validation.PrepareServiceName)
		if err != nil {
			errs = append(errs, err.Error())
		} else {
			addOpts.Name = applied
		}
	}
	if err := validation.Desc(addOpts.Desc); err != nil {
		errs = append(errs, err.Error())
	}
	if addOpts.Image == "" {
		errs = append(errs, "image argument is required")
	}

	minInstances := defaults.ServiceMinInstances
	if addOpts.MinInstances != nil {
		minInstances = *addOpts.MinInstances
	}
	maxInstances := defaults.ServiceMaxInstances
	if addOpts.MaxInstances != nil {
		maxInstances = *addOpts.MaxInstances
	}
	if err := validation.MinMaxInstances(minInstances, maxInstances); err != nil {
		errs = append(errs, err.Error())
	}
	if minInstances == 0 && maxInstances > 0 {
		errs = append(errs, "concurrency autoscaling requires a positive minimum instance count")
	}
	if addOpts.ConcurrencyTarget != nil {
		if err := validateConcurrencyTarget(*addOpts.ConcurrencyTarget); err != nil {
			errs = append(errs, err.Error())
		}
	}
	if addOpts.UsageLogRetention != nil {
		if err := validation.UsageLogRetention(*addOpts.UsageLogRetention); err != nil {
			errs = append(errs, err.Error())
		}
	}
	if addOpts.InstanceType != "" {
		if _, err := instance.NormalizeType(flags.ServiceInstanceType, addOpts.InstanceType); err != nil {
			errs = append(errs, err.Error())
		}
	}
	return errs
}

func (v *flagValidator) ValidateAddFlagsWithPlan(ctx context.Context, opts *ServiceAddOptions, project types.Project) []string {
	return v.ValidateAddFlags(ctx, opts)
}

func (v *flagValidator) ValidateEditFlags(ctx context.Context, opts *ServiceEditOptions) []string {
	editOpts := opts
	var errs []string

	if editOpts.Name == nil &&
		editOpts.Desc == nil &&
		!editOpts.ImageSet &&
		!editOpts.InstanceTypeSet &&
		editOpts.MinInstances == nil &&
		editOpts.MaxInstances == nil &&
		editOpts.ConcurrencyTarget == nil &&
		editOpts.UsageLogging == nil &&
		editOpts.UsageLogRetention == nil {
		errs = append(errs, fmt.Sprintf(
			"must provide at least one field to update (--%s, --%s, --%s, --%s, --%s, --%s, --%s, --%s, or --%s)",
			flags.Name, flags.Desc, flags.ServiceImage, flags.ServiceInstanceType,
			flags.ServiceMinInstances, flags.ServiceMaxInstances, flags.ServiceConcurrencyTarget,
			flags.ServiceUsageLogging, flags.ServiceUsageLogRetention,
		))
	}
	if editOpts.ImageSet && editOpts.Image == "" {
		errs = append(errs, fmt.Sprintf("--%s must not be empty when provided", flags.ServiceImage))
	}
	if editOpts.Name != nil {
		if *editOpts.Name == "" {
			errs = append(errs, fmt.Sprintf("service --%s is required", flags.Name))
		} else if err := command.ApplyPreparedNamePtr(ctx, "service", editOpts.Name, validation.PrepareServiceName); err != nil {
			errs = append(errs, err.Error())
		}
	}
	if editOpts.Desc != nil && *editOpts.Desc != "" {
		if err := validation.Desc(*editOpts.Desc); err != nil {
			errs = append(errs, err.Error())
		}
	}
	if editOpts.MinInstances != nil {
		if err := validation.MinMaxInstances(*editOpts.MinInstances, *editOpts.MinInstances); err != nil {
			errs = append(errs, err.Error())
		}
	}
	if editOpts.MaxInstances != nil {
		if err := validation.MinMaxInstances(0, *editOpts.MaxInstances); err != nil {
			errs = append(errs, err.Error())
		}
	}
	if editOpts.MinInstances != nil && editOpts.MaxInstances != nil {
		if err := validation.MinMaxInstances(*editOpts.MinInstances, *editOpts.MaxInstances); err != nil {
			errs = append(errs, err.Error())
		}
	}
	if editOpts.ConcurrencyTarget != nil {
		if err := validateConcurrencyTarget(*editOpts.ConcurrencyTarget); err != nil {
			errs = append(errs, err.Error())
		}
	}
	if editOpts.UsageLogRetention != nil {
		if err := validation.UsageLogRetention(*editOpts.UsageLogRetention); err != nil {
			errs = append(errs, err.Error())
		}
	}
	if editOpts.InstanceTypeSet && editOpts.InstanceType != "" {
		if _, err := instance.NormalizeType(flags.ServiceInstanceType, editOpts.InstanceType); err != nil {
			errs = append(errs, err.Error())
		}
	}
	return errs
}

func validateConcurrencyTarget(target float64) error {
	if target <= 0 || math.IsNaN(target) || math.IsInf(target, 0) {
		return fmt.Errorf("--%s must be a finite number greater than zero", flags.ServiceConcurrencyTarget)
	}
	return nil
}

func (v *flagValidator) ValidateEditFlagsWithPlan(ctx context.Context, opts *ServiceEditOptions, project types.Project) []string {
	return v.ValidateEditFlags(ctx, opts)
}
