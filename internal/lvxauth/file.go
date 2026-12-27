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

package lvxauth

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"
)

// fileManifest mirrors ServiceAuthManifest JSON with an optional per-key token
// for local fixtures. Tokens are never part of the deploy-written S3 schema.
type fileManifest struct {
	ServiceID    string         `json:"service_id"`
	Revision     int64          `json:"revision"`
	UpdatedAt    string         `json:"updated_at"`
	UsageLogging bool           `json:"usage_logging"`
	Endpoints    []fileEndpoint `json:"endpoints"`
}

type fileEndpoint struct {
	EndpointID            string    `json:"endpoint_id"`
	PathPrefix            string    `json:"path_prefix"`
	Hostname              string    `json:"hostname"`
	RequireAuth           bool      `json:"require_auth"`
	PublicRateLimitPerMin int       `json:"public_rate_limit_per_min,omitempty"`
	Keys                  []fileKey `json:"keys"`
}

type fileKey struct {
	KeyID           string `json:"key_id"`
	SecretARN       string `json:"secret_arn"`
	Token           string `json:"token"`
	RateLimitPerMin int    `json:"rate_limit_per_min"`
}

// LoadAllowlistFile reads a local auth JSON fixture into an Allowlist.
// Keys without a non-empty token are ignored (cloud mode resolves secret_arn via SM).
func LoadAllowlistFile(path string) (*Allowlist, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read auth config %q: %w", path, err)
	}
	var raw fileManifest
	if err := json.Unmarshal(data, &raw); err != nil {
		return nil, fmt.Errorf("decode auth config %q: %w", path, err)
	}

	out := &Allowlist{
		ServiceID:    raw.ServiceID,
		Revision:     raw.Revision,
		UsageLogging: raw.UsageLogging,
		Endpoints:    make([]EndpointRule, 0, len(raw.Endpoints)),
	}
	for _, ep := range raw.Endpoints {
		rule := EndpointRule{
			EndpointID:            ep.EndpointID,
			PathPrefix:            normalizePathPrefix(ep.PathPrefix),
			Hostname:              strings.TrimSpace(strings.ToLower(ep.Hostname)),
			RequireAuth:           ep.RequireAuth,
			PublicRateLimitPerMin: ep.PublicRateLimitPerMin,
			Keys:                  nil,
		}
		for _, k := range ep.Keys {
			token := strings.TrimSpace(k.Token)
			if token == "" {
				continue
			}
			rate := k.RateLimitPerMin
			if rate < 1 {
				rate = 1
			}
			rule.Keys = append(rule.Keys, KeyRule{
				KeyID:           k.KeyID,
				Token:           token,
				RateLimitPerMin: rate,
			})
		}
		if rule.Keys == nil {
			rule.Keys = []KeyRule{}
		}
		out.Endpoints = append(out.Endpoints, rule)
	}
	return out, nil
}
