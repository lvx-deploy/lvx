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

package image

import (
	"context"
	"fmt"

	"lvx-deploy/internal/command"
	"lvx-deploy/internal/flags"
	"lvx-deploy/internal/instance"
	"lvx-deploy/internal/types"
	"lvx-deploy/internal/validation"
)

type flagValidator struct{}

var _ command.PlanAwareFlagValidator[*ImageAddOptions, *ImageEditOptions] = (*flagValidator)(nil)

func (v *flagValidator) ValidateAddFlags(ctx context.Context, opts *ImageAddOptions) []string {
	return v.validateAddFlags(ctx, opts, nil)
}

func (v *flagValidator) ValidateAddFlagsWithPlan(ctx context.Context, opts *ImageAddOptions, project types.Project) []string {
	return v.validateAddFlags(ctx, opts, &project)
}

func (v *flagValidator) validateAddFlags(ctx context.Context, opts *ImageAddOptions, project *types.Project) []string {
	addOpts := opts
	var errs []string
	if _, _, err := validation.RuntimeArgEdits(addOpts.RuntimeArgs, addOpts.RemoveRuntimeArgs); err != nil {
		errs = append(errs, err.Error())
	}

	if addOpts.Name != "" {
		applied, err := command.ApplyPreparedName(ctx, "image", addOpts.Name, validation.PrepareImageName)
		if err != nil {
			errs = append(errs, err.Error())
		} else {
			addOpts.Name = applied
		}
	}

	if addOpts.Model == "" {
		errs = append(errs, "model reference argument is required")
	} else if err := v.validateImageModelSelector(addOpts.Model, project); err != nil {
		errs = append(errs, err.Error())
	}

	if addOpts.Runtime != "" {
		if err := validation.ServiceRuntimeSelector(addOpts.Runtime); err != nil {
			errs = append(errs, err.Error())
		}
	}

	if addOpts.InstanceType != "" {
		normalized, err := instance.NormalizeType(flags.ImageInstanceType, addOpts.InstanceType)
		if err != nil {
			errs = append(errs, err.Error())
		} else {
			addOpts.InstanceType = normalized
		}
	}
	return errs
}

func (v *flagValidator) ValidateEditFlags(ctx context.Context, opts *ImageEditOptions) []string {
	return v.validateEditFlags(ctx, opts, nil)
}

func (v *flagValidator) ValidateEditFlagsWithPlan(ctx context.Context, opts *ImageEditOptions, project types.Project) []string {
	return v.validateEditFlags(ctx, opts, &project)
}

func (v *flagValidator) validateEditFlags(ctx context.Context, opts *ImageEditOptions, project *types.Project) []string {
	editOpts := opts
	var errs []string

	if editOpts.Name == nil &&
		editOpts.Desc == nil &&
		!editOpts.ModelSet &&
		!editOpts.RuntimeSet &&
		!editOpts.InstanceTypeSet && !editOpts.tuningChanged() {
		errs = append(errs, fmt.Sprintf(
			"must provide at least one field to update (--%s, --%s, --%s, --%s, --%s, --runtime-arg, or --remove-runtime-arg)",
			flags.Name,
			flags.Desc,
			flags.ServiceModel,
			flags.ServiceRuntime,
			flags.ImageInstanceType,
		))
	}
	if _, _, err := validation.RuntimeArgEdits(editOpts.RuntimeArgs, editOpts.RemoveRuntimeArgs); err != nil {
		errs = append(errs, err.Error())
	}

	if editOpts.Name != nil {
		if *editOpts.Name == "" {
			errs = append(errs, fmt.Sprintf("image --%s must not be empty when provided", flags.Name))
		} else if err := command.ApplyPreparedNamePtr(ctx, "image", editOpts.Name, validation.PrepareImageName); err != nil {
			errs = append(errs, err.Error())
		}
	}

	if editOpts.Desc != nil && *editOpts.Desc != "" {
		if err := validation.Desc(*editOpts.Desc); err != nil {
			errs = append(errs, err.Error())
		}
	}

	if editOpts.ModelSet && editOpts.Model == "" {
		errs = append(errs, fmt.Sprintf("--%s must not be empty when provided", flags.ServiceModel))
	} else if editOpts.ModelSet && editOpts.Model != "" {
		if err := v.validateImageModelSelector(editOpts.Model, project); err != nil {
			errs = append(errs, err.Error())
		}
	}
	if editOpts.RuntimeSet && editOpts.Runtime == "" {
		errs = append(errs, fmt.Sprintf("--%s must not be empty when provided", flags.ServiceRuntime))
	} else if editOpts.RuntimeSet && editOpts.Runtime != "" {
		if err := validation.ServiceRuntimeSelector(editOpts.Runtime); err != nil {
			errs = append(errs, err.Error())
		}
	}

	if editOpts.InstanceTypeSet && editOpts.InstanceType != "" {
		normalized, err := instance.NormalizeType(flags.ImageInstanceType, editOpts.InstanceType)
		if err != nil {
			errs = append(errs, err.Error())
		} else {
			editOpts.InstanceType = normalized
		}
	}

	return errs
}

func (v *flagValidator) validateImageModelSelector(value string, project *types.Project) error {
	if project == nil {
		return validation.ServiceModelSelector(value)
	}
	return validation.ImageModelSelector(value, project.Assets.Models)
}
