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
	"lvx-deploy/internal/clioutput"
	"lvx-deploy/internal/defaults"
	"lvx-deploy/internal/types"
	"lvx-deploy/internal/types/plan"
	"time"
)

type updater struct{}

func (u *updater) UpdateComponent(ctx context.Context, component *plan.Model, editOpts *ModelEditOptions) (*plan.Model, error) {
	m := *component

	if editOpts.Name != nil {
		m.Name = *editOpts.Name
	}

	if editOpts.Desc != nil {
		m.Desc = *editOpts.Desc
	}

	if editOpts.SourceRefSet {
		repoID, revision := splitHFRef(editOpts.SourceRef)
		if revision == "" {
			revision = defaults.ModelRevision
		}

		clioutput.PrintResolvingModel(ctx, editOpts.SourceRef)

		detail, err := resolveHFModel(ctx, repoID, revision)
		if err != nil {
			return nil, fmt.Errorf("resolving HuggingFace model: %w", err)
		}
		clioutput.PrintResolvedModelDetail(ctx, detail.RequestURL, detail.RawBody)
		clioutput.PrintResolvedModelSummary(ctx, detail.Resolution)

		m.Ref = editOpts.SourceRef
		m.Resolved = &detail.Resolution
	}

	now := time.Now().UTC()
	m.Meta.UpdatedAt = &now

	return &m, nil
}

func (u *updater) ValidateCanUpdate(project types.Project, m *plan.Model, excludeID string) error {
	if m.Name == "" {
		return nil
	}

	for _, existing := range project.Assets.Models {
		if existing.Name == m.Name && existing.ID != excludeID {
			return fmt.Errorf("a model named %q already exists", m.Name)
		}
	}

	return nil
}
