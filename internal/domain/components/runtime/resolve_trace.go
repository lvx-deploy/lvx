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

package runtime

import "lvx-deploy/internal/domain/registry"

// ResolveTrace captures catalog and registry steps before the digest-pinned runtime snapshot.
type ResolveTrace struct {
	CatalogRef       string   `json:"catalog_ref"`
	CatalogTaggedURI string   `json:"catalog_tagged_uri"`
	RegistryTag      string   `json:"registry_resolved_tag,omitempty"`
	GitHubLatestTag  string   `json:"github_latest_tag,omitempty"`
	RequestURLs      []string `json:"request_urls,omitempty"`
	WireExchanges    []registry.WireExchange
}
