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

// Package authmanifest builds and fingerprints the desired per-service lvx-auth
// configuration without depending on deploy orchestration.
package authmanifest

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"sort"
	"time"

	"lvx-deploy/internal/types"
	"lvx-deploy/internal/types/common"
	"lvx-deploy/internal/types/state"
)

// Build compiles per-service auth manifests from the merged project. Manifests
// contain metadata only; plaintext key tokens are never included.
func Build(project types.Project, now time.Time) map[string]common.ServiceAuthManifest {
	previous := make(map[string][]string)
	for _, endpoint := range project.Endpoints {
		if endpoint.State.AWS != nil && len(endpoint.State.AWS.CutoverPreviousServices) > 0 {
			previous[endpoint.ID] = endpoint.State.AWS.CutoverPreviousServices
		}
	}
	return BuildCutover(project, now, previous)
}

func buildDesired(project types.Project, now time.Time) map[string]common.ServiceAuthManifest {
	now = now.UTC()
	revision := now.UnixMilli()
	updatedAt := now.Format(time.RFC3339)

	keysByEndpoint := map[string][]common.KeyAuthEntry{}
	for _, key := range project.Keys {
		if key.OnDeploy == common.ActionDelete || key.State.Status != state.KeyStatusActive || key.State.AWS == nil || key.State.AWS.SecretARN == "" {
			continue
		}
		if key.Plan.EndpointID == "" {
			continue
		}
		keysByEndpoint[key.Plan.EndpointID] = append(keysByEndpoint[key.Plan.EndpointID], common.KeyAuthEntry{
			KeyID:           key.ID,
			SecretARN:       key.State.AWS.SecretARN,
			SecretRevision:  key.State.AWS.SecretRevision,
			RateLimitPerMin: key.Plan.RateLimitPerMin,
		})
	}

	byService := map[string][]common.EndpointAuthRule{}
	for _, endpoint := range project.Endpoints {
		if endpoint.OnDeploy == common.ActionDelete || endpoint.Plan.ServiceID == "" {
			continue
		}
		keys := keysByEndpoint[endpoint.ID]
		if keys == nil {
			keys = []common.KeyAuthEntry{}
		}
		byService[endpoint.Plan.ServiceID] = append(byService[endpoint.Plan.ServiceID], common.EndpointAuthRule{
			EndpointID:            endpoint.ID,
			PathPrefix:            endpoint.Plan.PathPrefix,
			Hostname:              endpoint.Plan.Hostname,
			RequireAuth:           endpoint.RequiresAuth(),
			PublicRateLimitPerMin: endpoint.Plan.PublicRateLimitPerMin,
			Keys:                  keys,
		})
	}

	out := make(map[string]common.ServiceAuthManifest, len(project.Services))
	for _, service := range project.Services {
		if service.OnDeploy == common.ActionDelete || service.ID == "" {
			continue
		}
		endpoints := byService[service.ID]
		if endpoints == nil {
			endpoints = []common.EndpointAuthRule{}
		}
		out[service.ID] = common.ServiceAuthManifest{
			ServiceID:    service.ID,
			Revision:     revision,
			UpdatedAt:    updatedAt,
			UsageLogging: service.Plan.Logging.Usage.IsEnabled(),
			Endpoints:    endpoints,
		}
	}
	return out
}

// BuildCutover keeps the desired endpoint policy on its previous targets while
// routing changes propagate. The overlap is derived from current desired keys
// and policy on each call, so key revocations and endpoint deletes still apply.
// Callers must persist the previous-target mapping before changing routing.
func BuildCutover(project types.Project, now time.Time, previousTargets map[string][]string) map[string]common.ServiceAuthManifest {
	manifests := buildDesired(project, now)
	for _, endpoint := range project.Endpoints {
		if endpoint.OnDeploy == common.ActionDelete || endpoint.Plan.ServiceID == "" {
			continue
		}
		current, ok := manifests[endpoint.Plan.ServiceID]
		if !ok {
			continue
		}
		var rule *common.EndpointAuthRule
		for i := range current.Endpoints {
			if current.Endpoints[i].EndpointID == endpoint.ID {
				rule = &current.Endpoints[i]
				break
			}
		}
		if rule == nil {
			continue
		}
		seen := map[string]bool{endpoint.Plan.ServiceID: true}
		for _, serviceID := range previousTargets[endpoint.ID] {
			if serviceID == "" || seen[serviceID] {
				continue
			}
			seen[serviceID] = true
			previous, exists := manifests[serviceID]
			if !exists {
				continue
			}
			previous.Endpoints = append(previous.Endpoints, *rule)
			manifests[serviceID] = previous
		}
	}
	return manifests
}

// Fingerprint returns a stable digest of manifest policy. Write-time revision
// fields are excluded, and endpoint/key ordering is canonicalized.
func Fingerprint(manifest common.ServiceAuthManifest) string {
	canonical := manifest
	canonical.Revision = 0
	canonical.UpdatedAt = ""
	canonical.Endpoints = append([]common.EndpointAuthRule(nil), manifest.Endpoints...)
	for i := range canonical.Endpoints {
		canonical.Endpoints[i].Keys = append([]common.KeyAuthEntry(nil), canonical.Endpoints[i].Keys...)
		sort.Slice(canonical.Endpoints[i].Keys, func(a, b int) bool {
			return canonical.Endpoints[i].Keys[a].KeyID < canonical.Endpoints[i].Keys[b].KeyID
		})
	}
	sort.Slice(canonical.Endpoints, func(i, j int) bool {
		return canonical.Endpoints[i].EndpointID < canonical.Endpoints[j].EndpointID
	})
	encoded, err := json.Marshal(canonical)
	if err != nil {
		return "" // ServiceAuthManifest currently contains only JSON-safe fields.
	}
	sum := sha256.Sum256(encoded)
	return "sha256:" + hex.EncodeToString(sum[:])
}

// DesiredFingerprints returns the desired semantic digest for every manifest.
func DesiredFingerprints(manifests map[string]common.ServiceAuthManifest) map[string]string {
	out := make(map[string]string, len(manifests))
	for serviceID, manifest := range manifests {
		out[serviceID] = Fingerprint(manifest)
	}
	return out
}
