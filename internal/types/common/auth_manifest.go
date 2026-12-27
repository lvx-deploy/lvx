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

package common

// ServiceAuthManifest is the per-service auth allowlist written to the project
// S3 bucket at .lvx-deploy/auth/<service-id>.json.
//
// It holds metadata only (ARNs, rate limits, require_auth). Plaintext API tokens
// are never stored here - the sidecar resolves secret_arn from Secrets Manager.
type ServiceAuthManifest struct {
	ServiceID string `json:"service_id"`
	Revision  int64  `json:"revision"`
	UpdatedAt string `json:"updated_at"`
	// UsageLogging tells lvx-auth to emit a usage event per inference request.
	UsageLogging bool               `json:"usage_logging"`
	Endpoints    []EndpointAuthRule `json:"endpoints"`
}

// EndpointAuthRule describes auth policy and allowed keys for one endpoint.
type EndpointAuthRule struct {
	EndpointID            string         `json:"endpoint_id"`
	PathPrefix            string         `json:"path_prefix"`
	Hostname              string         `json:"hostname"`
	RequireAuth           bool           `json:"require_auth"`
	PublicRateLimitPerMin int            `json:"public_rate_limit_per_min,omitempty"` // PublicRateLimitPerMin applies when RequireAuth is false (0 = sidecar default).
	Keys                  []KeyAuthEntry `json:"keys"`
}

// KeyAuthEntry points at a Secrets Manager secret for an ACTIVE API key.
type KeyAuthEntry struct {
	KeyID           string `json:"key_id"`
	SecretARN       string `json:"secret_arn"`
	SecretRevision  int64  `json:"secret_revision,omitempty"`
	RateLimitPerMin int    `json:"rate_limit_per_min"`
}
