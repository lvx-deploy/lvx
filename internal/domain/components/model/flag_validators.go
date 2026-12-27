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

package model

import (
	"context"
	"fmt"

	"lvx-deploy/internal/command"
	"lvx-deploy/internal/flags"
	"lvx-deploy/internal/validation"
)

type flagValidator struct{}

// ValidateAddFlags validates flags for adding a model.
func (v *flagValidator) ValidateAddFlags(ctx context.Context, opts *ModelAddOptions) []string {
	addOpts := opts
	var errs []string

	if err := validation.Desc(addOpts.Desc); err != nil {
		errs = append(errs, err.Error())
	}

	if addOpts.Ref == "" {
		errs = append(errs, "model source argument is required")
	} else if err := validation.HFModelRef(addOpts.Ref); err != nil {
		errs = append(errs, err.Error())
	}

	if addOpts.Name != "" {
		applied, err := command.ApplyPreparedName(ctx, "model", addOpts.Name, validation.PrepareModelName)
		if err != nil {
			errs = append(errs, err.Error())
		} else {
			addOpts.Name = applied
		}
	}

	return errs
}

// ValidateEditFlags validates flags for editing a model.
func (v *flagValidator) ValidateEditFlags(ctx context.Context, opts *ModelEditOptions) []string {
	editOpts := opts
	var errs []string

	if editOpts.Name == nil &&
		editOpts.Desc == nil &&
		!editOpts.SourceRefSet {
		errs = append(errs, fmt.Sprintf(
			"must provide at least one field to update (--%s, --%s, or --%s)",
			flags.Name,
			flags.Desc,
			flags.ModelRef,
		))
	}

	if editOpts.Name != nil {
		if *editOpts.Name == "" {
			errs = append(errs, fmt.Sprintf("model --%s must not be empty when provided", flags.Name))
		} else if err := command.ApplyPreparedNamePtr(ctx, "model", editOpts.Name, validation.PrepareModelName); err != nil {
			errs = append(errs, err.Error())
		}
	}

	if editOpts.Desc != nil && *editOpts.Desc != "" {
		if err := validation.Desc(*editOpts.Desc); err != nil {
			errs = append(errs, err.Error())
		}
	}

	if editOpts.SourceRefSet {
		if err := validation.HFModelRef(editOpts.SourceRef); err != nil {
			errs = append(errs, err.Error())
		}
	}

	return errs
}
