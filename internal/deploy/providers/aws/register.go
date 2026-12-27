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

package aws

import (
	"context"
	"fmt"

	"lvx-deploy/internal/deploy"
	"lvx-deploy/internal/types"
	"lvx-deploy/internal/types/common"
)

var (
	_ deploy.NetworkProvider            = (*Provider)(nil)
	_ deploy.ServiceProvider            = (*Provider)(nil)
	_ deploy.EndpointProvider           = (*Provider)(nil)
	_ deploy.ProjectStorageProvider     = (*Provider)(nil)
	_ deploy.CredentialsProvider        = (*Provider)(nil)
	_ deploy.KeyProvider                = (*Provider)(nil)
	_ deploy.AuthManifestProvider       = (*Provider)(nil)
	_ deploy.ModelStagingProvider       = (*Provider)(nil)
	_ deploy.ImageBuildProvider         = (*Provider)(nil)
	_ deploy.StagingReconciler          = (*Provider)(nil)
	_ deploy.StagingDrainer             = (*Provider)(nil)
	_ deploy.ModelDeleteProvider        = (*Provider)(nil)
	_ deploy.ImageDeleteProvider        = (*Provider)(nil)
	_ deploy.ProjectShellDeleteProvider = (*Provider)(nil)
)

// RegisterForDeploy creates, initializes, and registers the AWS provider on the orchestrator.
func RegisterForDeploy(ctx context.Context, orchestrator *deploy.Orchestrator, plan *types.Project) error {
	if orchestrator == nil || plan == nil {
		return fmt.Errorf("orchestrator and plan are required")
	}

	provider, err := NewProvider(plan)
	if err != nil {
		return fmt.Errorf("failed to create AWS provider: %w", err)
	}
	if err := provider.Initialize(ctx); err != nil {
		return fmt.Errorf("failed to initialize AWS provider: %w", err)
	}
	if err := provider.Validate(ctx); err != nil {
		return fmt.Errorf("failed to validate AWS provider: %w", err)
	}

	orchestrator.RegisterProvider(common.ProviderAWS, provider)
	return nil
}
