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

package deploy

import (
	"time"

	"lvx-deploy/internal/types/common"
	"lvx-deploy/internal/types/state"
)

// setObservedProvider replaces observed provider state and refreshes the
// detached runtime view retained by cloud providers.
func (o *Orchestrator) setObservedProvider(provider state.ProjectProvider) {
	o.StateProject.Provider = cloneObservedProvider(provider)
	if o.Project != nil {
		o.Project.StateProvider = cloneObservedProvider(provider)
	}
}

// updateObservedAWS applies a provider change to a detached snapshot and then
// refreshes the provider-facing project reference.
func (o *Orchestrator) updateObservedAWS(change func(*state.ProviderAWS)) {
	provider := cloneObservedProvider(o.StateProject.Provider)
	if provider.AWS == nil {
		provider.AWS = &state.ProviderAWS{}
	}
	change(provider.AWS)
	o.setObservedProvider(provider)
}

// projectStorageTransition produces a detached provider state after storage is
// ensured. The previous snapshot remains safe for callers to retain.
func projectStorageTransition(provider state.ProjectProvider, bucket, account, region string, now time.Time) state.ProjectProvider {
	provider = cloneObservedProvider(provider)
	if provider.AWS == nil {
		provider.AWS = &state.ProviderAWS{}
	}
	aws := provider.AWS
	if region != "" {
		aws.Region = region
	}
	if account != "" {
		aws.AccountID = account
	}
	aws.Storage = state.Storage{BucketName: bucket, Meta: common.ComponentMeta{CreatedAt: now}}
	return provider
}

func (o *Orchestrator) recordProjectStorage(bucket, account, region string, now time.Time) {
	o.setObservedProvider(projectStorageTransition(o.StateProject.Provider, bucket, account, region, now))
}
