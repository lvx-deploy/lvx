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

	"lvx-deploy/internal/clioutput"
	"lvx-deploy/internal/id"
	"lvx-deploy/internal/types"
	"lvx-deploy/internal/types/common"
	"lvx-deploy/internal/types/plan"
)

type adder struct{}

func (a *adder) AddNew(ctx context.Context, addOpts *ModelAddOptions, _ *types.Project) (plan.Model, error) {

	clioutput.PrintResolvingModel(ctx, addOpts.Ref)

	detail, err := ResolveFromRefDetail(ctx, addOpts.Ref)
	if err != nil {
		return plan.Model{}, fmt.Errorf("resolving HuggingFace model: %w", err)
	}
	clioutput.PrintResolvedModelDetail(ctx, detail.RequestURL, detail.RawBody)
	clioutput.PrintResolvedModelSummary(ctx, detail.Resolution)

	newModel := plan.Model{
		Component: plan.Component{
			ID: id.NewModelID(),
			Meta: common.ComponentMeta{
				CreatedAt: time.Now().UTC(),
			},
		},
		Ref:      addOpts.Ref,
		Resolved: &detail.Resolution,
	}

	newModel.Name = addOpts.Name
	newModel.Desc = addOpts.Desc

	return newModel, nil
}

func (a *adder) ValidateCanAdd(project types.Project, m plan.Model) error {
	if m.Name == "" {
		return nil
	}

	for _, existing := range project.Assets.Models {
		if existing.Name == m.Name {
			return fmt.Errorf("a model named %q already exists", m.Name)
		}
	}

	return nil
}
