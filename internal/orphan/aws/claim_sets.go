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
	"strings"

	"lvx-deploy/internal/types/state"
)

// ClaimSets holds state-derived IDs used to decide whether a discovered AWS
// resource is still claimed by lvx-state.yaml.
type ClaimSets struct {
	ServiceIDs  []string
	EndpointIDs []string
	// ImageIDs includes image component IDs and AMI IDs claimed by state.
	ImageIDs []string
	// ImageTaskIDs are image component IDs that may own .lvx-deploy/tasks/image/ scratch
	// (non-READY only).
	ImageTaskIDs []string
	// ModelIDs are all model component IDs in state (deliverable claims).
	ModelIDs []string
	// ModelTaskIDs are model IDs that may own .lvx-deploy/tasks/model/ scratch (non-READY).
	ModelTaskIDs []string
	// ReadyModelIDs are models with Status READY (integrity scan targets).
	ReadyModelIDs []string
	// CertificateARNs are ACM certificate ARNs recorded on network.aws.edge.certificates.
	CertificateARNs []string
	// KeySecretARNs are Secrets Manager ARNs recorded on keys[].aws.secret_arn.
	KeySecretARNs []string
	// KeyIDs are API key component IDs recorded in state.
	KeyIDs []string
}

// ClaimSetsFromState builds claim keys from the deployed state project.
func ClaimSetsFromState(sp state.Project) ClaimSets {
	claims := ClaimSets{
		ServiceIDs:    make([]string, 0, len(sp.Services)),
		EndpointIDs:   make([]string, 0, len(sp.Endpoints)),
		ImageIDs:      make([]string, 0, len(sp.Images)*2),
		ImageTaskIDs:  make([]string, 0, len(sp.Images)),
		ModelIDs:      make([]string, 0, len(sp.Models)),
		ModelTaskIDs:  make([]string, 0, len(sp.Models)),
		ReadyModelIDs: make([]string, 0, len(sp.Models)),
		KeySecretARNs: make([]string, 0, len(sp.Keys)),
		KeyIDs:        make([]string, 0, len(sp.Keys)),
	}
	for _, srv := range sp.Services {
		claims.ServiceIDs = append(claims.ServiceIDs, srv.ID)
	}
	for _, ept := range sp.Endpoints {
		claims.EndpointIDs = append(claims.EndpointIDs, ept.ID)
	}
	for _, img := range sp.Images {
		claims.ImageIDs = append(claims.ImageIDs, img.ID)
		if ami := strings.TrimSpace(img.Build.Destination.AMIID); ami != "" {
			claims.ImageIDs = append(claims.ImageIDs, ami)
		}
		if img.Status != state.ImageStatusReady {
			claims.ImageTaskIDs = append(claims.ImageTaskIDs, img.ID)
		}
	}
	for _, m := range sp.Models {
		claims.ModelIDs = append(claims.ModelIDs, m.ID)
		if m.Status == state.ModelStatusReady {
			claims.ReadyModelIDs = append(claims.ReadyModelIDs, m.ID)
		} else {
			claims.ModelTaskIDs = append(claims.ModelTaskIDs, m.ID)
		}
	}
	for _, k := range sp.Keys {
		claims.KeyIDs = append(claims.KeyIDs, k.ID)
		if k.AWS != nil {
			if arn := strings.TrimSpace(k.AWS.SecretARN); arn != "" {
				claims.KeySecretARNs = append(claims.KeySecretARNs, arn)
			}
		}
	}
	if sp.Network.AWS != nil {
		for _, cert := range sp.Network.AWS.Edge.Certificates {
			if arn := strings.TrimSpace(cert.ARN); arn != "" {
				claims.CertificateARNs = append(claims.CertificateARNs, arn)
			}
		}
	}
	return claims
}

func toClaimSet(ids []string) map[string]struct{} {
	out := make(map[string]struct{}, len(ids))
	for _, id := range ids {
		id = strings.TrimSpace(id)
		if id == "" {
			continue
		}
		out[id] = struct{}{}
	}
	return out
}
