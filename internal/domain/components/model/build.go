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
	"time"

	"lvx-deploy/internal/defaults"
	"lvx-deploy/internal/id"
	"lvx-deploy/internal/types/common"
	"lvx-deploy/internal/types/plan"
)

// BuildFromRef resolves a HuggingFace model ref and returns a new plan.Model (not yet persisted).
func BuildFromRef(ctx context.Context, ref string) (plan.Model, error) {
	resolved, err := ResolveFromRef(ctx, ref)
	if err != nil {
		return plan.Model{}, err
	}

	return plan.Model{
		Component: plan.Component{
			ID: id.NewModelID(),
			Meta: common.ComponentMeta{
				CreatedAt: time.Now().UTC(),
			},
		},
		Ref:      ref,
		Resolved: &resolved,
	}, nil
}

// ResolveFromRef resolves a HuggingFace model ref without creating a plan.Model.
func ResolveFromRef(ctx context.Context, ref string) (plan.ModelResolution, error) {
	detail, err := ResolveFromRefDetail(ctx, ref)
	if err != nil {
		return plan.ModelResolution{}, err
	}
	return detail.Resolution, nil
}

// ResolveFromRefDetail resolves a HuggingFace model ref and returns the raw API body.
func ResolveFromRefDetail(ctx context.Context, ref string) (RefResolveDetail, error) {
	repoID, revision := splitHFRef(ref)
	if repoID == "" {
		return RefResolveDetail{}, fmt.Errorf("invalid HuggingFace model ref %q", ref)
	}
	if revision == "" {
		revision = defaults.ModelRevision
	}
	return resolveHFModel(ctx, repoID, revision)
}
