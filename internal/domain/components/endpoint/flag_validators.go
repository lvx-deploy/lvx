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
	"fmt"

	"lvx-deploy/internal/command"
	"lvx-deploy/internal/flags"
	"lvx-deploy/internal/validation"
)

type flagValidator struct{}

func (v *flagValidator) ValidateAddFlags(ctx context.Context, opts *EndpointAddOptions) []string {
	addOpts := opts
	var errs []string

	if addOpts.Name != "" {
		applied, err := command.ApplyPreparedName(ctx, "endpoint", addOpts.Name, validation.PrepareEndpointName)
		if err != nil {
			errs = append(errs, err.Error())
		} else {
			addOpts.Name = applied
		}
	}

	if addOpts.Desc != "" {
		if err := validation.Desc(addOpts.Desc); err != nil {
			errs = append(errs, err.Error())
		}
	}

	if err := validation.Hostname(addOpts.Hostname); err != nil {
		errs = append(errs, err.Error())
	}

	addOpts.PathPrefix = validation.EnsurePathPrefixLeadingSlash(addOpts.PathPrefix)
	if err := validation.PathPrefix(addOpts.PathPrefix); err != nil {
		errs = append(errs, err.Error())
	}

	if addOpts.WithKey.Enabled() && !addOpts.RequireAuth {
		errs = append(errs, fmt.Sprintf(
			"--%s cannot be used with --%s=false (anonymous endpoints do not use API keys)",
			flags.EndpointWithKey,
			flags.EndpointRequireAuth,
		))
	}

	if addOpts.PublicRateLimitPerMin != nil {
		if err := validation.RateLimitPerMin(*addOpts.PublicRateLimitPerMin); err != nil {
			errs = append(errs, err.Error())
		}
	}

	if addOpts.WithKey.ExplicitlyNamed() {
		applied, err := command.ApplyPreparedName(ctx, "key", addOpts.WithKey.ExplicitName(), validation.PrepareKeyName)
		if err != nil {
			errs = append(errs, err.Error())
		} else {
			addOpts.WithKey.SetExplicitName(applied)
		}
	}

	if addOpts.WithKey.Enabled() && addOpts.WithKeyRateLimitPerMin != nil {
		if err := validation.RateLimitPerMin(*addOpts.WithKeyRateLimitPerMin); err != nil {
			errs = append(errs, err.Error())
		}
	}

	return errs
}

func (v *flagValidator) ValidateEditFlags(ctx context.Context, opts *EndpointEditOptions) []string {
	editOpts := opts
	var errs []string

	if editOpts.Name == nil &&
		editOpts.Desc == nil &&
		!editOpts.ServiceSet &&
		editOpts.Hostname == nil &&
		editOpts.PathPrefix == nil &&
		editOpts.RequireAuth == nil &&
		editOpts.PublicRateLimitPerMin == nil {
		errs = append(errs, fmt.Sprintf(
			"must provide at least one field to update (--%s, --%s, --%s, --%s, --%s, --%s, or --%s)",
			flags.Name,
			flags.Desc,
			flags.EndpointService,
			flags.EndpointHostname,
			flags.EndpointPathPrefix,
			flags.EndpointRequireAuth,
			flags.EndpointPublicRateLimit,
		))
	}

	if editOpts.ServiceSet && editOpts.Service == "" {
		errs = append(errs, fmt.Sprintf("--%s must not be empty when provided", flags.EndpointService))
	}

	if editOpts.Name != nil && *editOpts.Name != "" {
		if err := command.ApplyPreparedNamePtr(ctx, "endpoint", editOpts.Name, validation.PrepareEndpointName); err != nil {
			errs = append(errs, err.Error())
		}
	}

	if editOpts.Desc != nil && *editOpts.Desc != "" {
		if err := validation.Desc(*editOpts.Desc); err != nil {
			errs = append(errs, err.Error())
		}
	}

	if editOpts.Hostname != nil {
		if err := validation.Hostname(*editOpts.Hostname); err != nil {
			errs = append(errs, err.Error())
		}
	}

	if editOpts.PathPrefix != nil {
		normalized := validation.EnsurePathPrefixLeadingSlash(*editOpts.PathPrefix)
		editOpts.PathPrefix = &normalized
		if err := validation.PathPrefix(normalized); err != nil {
			errs = append(errs, err.Error())
		}
	}

	return errs
}
