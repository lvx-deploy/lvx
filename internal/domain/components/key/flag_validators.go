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
	"context"
	"fmt"

	"lvx-deploy/internal/command"
	"lvx-deploy/internal/flags"
	"lvx-deploy/internal/validation"
)

type flagValidator struct{}

func (v *flagValidator) ValidateAddFlags(ctx context.Context, opts *KeyAddOptions) []string {
	addOpts := opts
	var errs []string

	if addOpts.Name != "" {
		applied, err := command.ApplyPreparedName(ctx, "key", addOpts.Name, validation.PrepareKeyName)
		if err != nil {
			errs = append(errs, err.Error())
		} else {
			addOpts.Name = applied
		}
		// Note: Name uniqueness is enforced in command execution layer (executeAdd/executeEdit)
		// which has access to the full project plan
	}

	if addOpts.Desc != "" {
		if err := validation.Desc(addOpts.Desc); err != nil {
			errs = append(errs, err.Error())
		}
	}

	// Note: Endpoint existence is validated in adder (executeAdd has access to full project)

	if addOpts.RateLimitPerMin != nil {
		if err := validation.RateLimitPerMin(*addOpts.RateLimitPerMin); err != nil {
			errs = append(errs, err.Error())
		}
	}

	return errs
}

func (v *flagValidator) ValidateEditFlags(ctx context.Context, opts *KeyEditOptions) []string {
	editOpts := opts
	var errMsgs []string

	if editOpts.Name == nil &&
		editOpts.Desc == nil &&
		editOpts.RateLimitPerMin == nil {
		errMsgs = append(
			errMsgs,
			fmt.Sprintf("must provide at least one field to update (--%s, --%s, or --%s)",
				flags.Name,
				flags.Desc,
				flags.KeyRateLimitPerMin,
			),
		)
	}

	if editOpts.Name != nil && *editOpts.Name != "" {
		if err := command.ApplyPreparedNamePtr(ctx, "key", editOpts.Name, validation.PrepareKeyName); err != nil {
			errMsgs = append(errMsgs, err.Error())
		}
	}

	if editOpts.Desc != nil && *editOpts.Desc != "" {
		if err := validation.Desc(*editOpts.Desc); err != nil {
			errMsgs = append(errMsgs, err.Error())
		}
	}

	if editOpts.RateLimitPerMin != nil {
		if err := validation.RateLimitPerMin(*editOpts.RateLimitPerMin); err != nil {
			errMsgs = append(errMsgs, err.Error())
		}
	}

	return errMsgs
}
