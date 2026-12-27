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

package deployinit

import (
	"context"

	"lvx-deploy/internal/deploy"
	"lvx-deploy/internal/deploy/providers/aws"
	"lvx-deploy/internal/types"
	"lvx-deploy/internal/types/common"
)

// RegisterProviders creates and registers cloud providers needed for deployment.
func RegisterProviders(ctx context.Context, orchestrator *deploy.Orchestrator, plan *types.Project) error {
	if !needsAWS(plan) {
		return nil
	}
	return aws.RegisterForDeploy(ctx, orchestrator, plan)
}

func needsAWS(plan *types.Project) bool {
	if plan == nil {
		return false
	}
	if plan.Network != nil || plan.Provider.AWS != nil {
		return true
	}

	if plan.Provider.AWS != nil {
		for _, m := range plan.Assets.Models {
			if m.OnDeploy != common.ActionDelete {
				return true
			}
		}
		for _, img := range plan.Assets.Images {
			if img.OnDeploy != common.ActionDelete {
				return true
			}
		}
	}

	for _, service := range plan.Services {
		if service.OnDeploy != common.ActionDelete {
			return true
		}
	}
	return false
}
