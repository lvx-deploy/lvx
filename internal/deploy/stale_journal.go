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
	"context"
	"fmt"

	"lvx-deploy/internal/deploy/deployment"
	"lvx-deploy/internal/servicebind"
	"lvx-deploy/internal/types"
	"lvx-deploy/internal/types/state"
)

// StaleJournalEntry reports a journal resource handle in state that no longer
// exists in AWS (after the same reconcile logic used during deploy).
type StaleJournalEntry = deployment.StaleJournalEntry

// StaleJournalScanner is implemented by AWS deployers that can compare journal
// breadcrumbs in state against live AWS reality.
type StaleJournalScanner interface {
	ScanStaleJournalResources(ctx context.Context) ([]StaleJournalEntry, error)
}

// ScanStaleJournalResources walks deployed components in project state and returns
// journal handles that reconcile would clear. Does not mutate state files.
func ScanStaleJournalResources(ctx context.Context, provider CloudProvider, project *types.Project) ([]StaleJournalEntry, error) {
	if provider == nil || project == nil {
		return nil, nil
	}

	var entries []StaleJournalEntry

	if project.Network != nil && journalHasResources(project.Network.State.AWSDeployJournal()) {
		capability, err := requireCapability[NetworkProvider](provider, "network stale journal scan")
		if err != nil {
			return nil, err
		}
		deployer := capability.NetworkDeployer(networkProviderSnapshot(*project.Network))
		scanner, ok := deployer.(StaleJournalScanner)
		if !ok {
			return nil, fmt.Errorf("network deployer does not support stale journal scan")
		}
		found, err := scanner.ScanStaleJournalResources(ctx)
		if err != nil {
			return nil, fmt.Errorf("network stale journal scan: %w", err)
		}
		entries = append(entries, found...)
	}

	for _, srv := range project.Services {
		if !journalHasResources(srv.State.DeployJournal) {
			continue
		}
		bound, err := servicebind.BindServiceAssets(srv, project.Assets)
		if err != nil {
			return nil, fmt.Errorf("service %s: %w", srv.DisplayName(), err)
		}
		capability, err := requireCapability[ServiceProvider](provider, "service stale journal scan")
		if err != nil {
			return nil, err
		}
		deployer := capability.ServiceDeployer(serviceProviderSnapshot(bound))
		scanner, ok := deployer.(StaleJournalScanner)
		if !ok {
			return nil, fmt.Errorf("service deployer for %s does not support stale journal scan", srv.ID)
		}
		found, err := scanner.ScanStaleJournalResources(ctx)
		if err != nil {
			return nil, fmt.Errorf("service %s stale journal scan: %w", srv.DisplayName(), err)
		}
		entries = append(entries, found...)
	}

	for _, endpoint := range project.Endpoints {
		if endpoint.State.AWS == nil || !journalHasResources(endpoint.State.AWS.DeployJournal) {
			continue
		}
		service, err := serviceForEndpoint(*project, endpoint)
		if err != nil {
			return nil, err
		}
		capability, err := requireCapability[EndpointProvider](provider, "endpoint stale journal scan")
		if err != nil {
			return nil, err
		}
		deployer := capability.EndpointDeployer(endpoint, service)
		if binder, ok := deployer.(NetworkBindingEndpointDeployer); ok && project.Network != nil {
			binder.BindNetwork(project.Network)
		}
		scanner, ok := deployer.(StaleJournalScanner)
		if !ok {
			return nil, fmt.Errorf("endpoint deployer for %s does not support stale journal scan", endpoint.ID)
		}
		found, err := scanner.ScanStaleJournalResources(ctx)
		if err != nil {
			return nil, fmt.Errorf("endpoint %s stale journal scan: %w", endpoint.DisplayName(), err)
		}
		entries = append(entries, found...)
	}

	deployment.SortStaleJournalEntries(entries)
	return entries, nil
}

func serviceForEndpoint(project types.Project, endpoint types.Endpoint) (types.Service, error) {
	serviceID := endpoint.Plan.ServiceID
	if serviceID == "" {
		return types.Service{}, fmt.Errorf("endpoint %s has no service_id", endpoint.DisplayName())
	}
	for _, srv := range project.Services {
		if srv.ID == serviceID {
			return srv, nil
		}
	}
	return types.Service{}, fmt.Errorf("endpoint %s references unknown service %s", endpoint.DisplayName(), serviceID)
}

func journalHasResources(journal *state.AWSDeployJournal) bool {
	if journal == nil || len(journal.Resources) == 0 {
		return false
	}
	for _, res := range journal.Resources {
		if ResourceRefDisplay(res) != "" {
			return true
		}
	}
	return false
}

// CopyJournalResources returns a shallow copy of journal resource breadcrumbs.
func CopyJournalResources(journal *state.AWSDeployJournal) map[string]state.AWSDeployResource {
	return deployment.CopyJournalResources(journal)
}

// ResourceRefDisplay returns the primary handle from a journal resource entry.
func ResourceRefDisplay(res state.AWSDeployResource) string {
	return deployment.ResourceRefDisplay(res)
}

// DiffStaleJournal compares journal breadcrumbs before and after AWS reconcile.
func DiffStaleJournal(
	before map[string]state.AWSDeployResource,
	after map[string]state.AWSDeployResource,
	componentKind string,
	componentID string,
	componentName string,
) []StaleJournalEntry {
	return deployment.DiffStaleJournal(before, after, componentKind, componentID, componentName)
}

// MapNetworkJournalResources builds journal resource entries from a network deployment snapshot.
func MapNetworkJournalResources(dep *NetworkDeployment) map[string]state.AWSDeployResource {
	return deployment.MapNetworkJournalResources(dep)
}

// MapServiceJournalResources builds journal resource entries from a service deployment snapshot.
func MapServiceJournalResources(dep *ServiceDeployment) map[string]state.AWSDeployResource {
	return deployment.MapServiceJournalResources(dep)
}

// MapEndpointJournalResources builds journal resource entries from an endpoint deployment snapshot.
func MapEndpointJournalResources(dep *EndpointDeployment) map[string]state.AWSDeployResource {
	return deployment.MapEndpointJournalResources(dep)
}
