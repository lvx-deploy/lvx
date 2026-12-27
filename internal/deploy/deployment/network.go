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

package deployment

// NetworkDeployment contains metadata about the deployed network infrastructure.
type NetworkDeployment struct {
	Provider                   string                            `json:"provider"`
	Region                     string                            `json:"region"`
	Resources                  map[string]string                 `json:"resources"` // Provider-specific resource IDs
	ModelArtifacts             map[string]NetworkModelArtifact   `json:"model_artifacts,omitempty"`
	RuntimeArtifacts           map[string]NetworkRuntimeArtifact `json:"runtime_artifacts,omitempty"`
	LoadBalancerURL            string                            `json:"load_balancer_url"` // ALB DNS name or equivalent
	AvailabilityZones          []string                          `json:"availability_zones,omitempty"`
	VPCCIDR                    string                            `json:"vpc_cidr,omitempty"`
	PublicSubnetIDs            []string                          `json:"public_subnet_ids,omitempty"`
	PublicSubnetCIDRs          []string                          `json:"public_subnet_cidrs,omitempty"`
	PrivateSubnetIDs           []string                          `json:"private_subnet_ids,omitempty"`
	PrivateSubnetCIDRs         []string                          `json:"private_subnet_cidrs,omitempty"`
	PublicRouteTableID         string                            `json:"public_route_table_id,omitempty"`
	ListenerARN                string                            `json:"listener_arn,omitempty"`       // HTTP :80
	ListenerHTTPSARN           string                            `json:"listener_https_arn,omitempty"` // HTTPS :443
	WebACLARN                  string                            `json:"web_acl_arn,omitempty"`
	EdgeWAFAssociated          bool                              `json:"edge_waf_associated,omitempty"`
	EdgeWAFChatBodySizePolicy  string                            `json:"edge_waf_chat_body_size_policy,omitempty"`
	EdgeWAFRateLimitPerFiveMin int                               `json:"edge_waf_rate_limit_per_5min,omitempty"`
	AccountID                  string                            `json:"account_id,omitempty"`
	DockerHubCredentialsARN    string                            `json:"docker_hub_credentials_arn,omitempty"`
	CreatedAt                  string                            `json:"created_at"`
	UpdatedAt                  string                            `json:"updated_at"`
}

// NetworkModelArtifact describes a staged model artifact discoverable by ID.
type NetworkModelArtifact struct {
	Bucket string `json:"bucket"`
}

// NetworkRuntimeArtifact describes a project-level pre-warmed runtime cache entry.
type NetworkRuntimeArtifact struct {
	CachedImageURI         string `json:"cached_image_uri,omitempty"`
	PullThroughCachePrefix string `json:"pull_through_cache_prefix,omitempty"`
	CachedRepository       string `json:"cached_repository,omitempty"`
}
