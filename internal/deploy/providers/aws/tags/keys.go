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

package tags

import "strings"

// Prefix is the AWS resource tag namespace for LVX Deploy (distinct from CLI shorthand "lvx").
const Prefix = "lvx-deploy:"

var (
	// KeyManaged marks resources created and owned by LVX Deploy.
	KeyManaged = Key("managed")
	// KeyProjectID scopes a resource to an LVX Deploy project.
	KeyProjectID = Key("project_id")
	// KeyComponent is the high-level component kind (network, service, …).
	KeyComponent = Key("component")
	// KeyResource is the resource-type tag (subnet, ami, …).
	KeyResource = Key("resource")
)

// Key returns a fully qualified LVX Deploy tag key (e.g. lvx-deploy:managed).
func Key(suffix string) string {
	suffix = strings.TrimSpace(suffix)
	suffix = strings.TrimPrefix(suffix, Prefix)
	return Prefix + suffix
}

// TagFilterName returns the EC2/ASG Describe* filter name for a tag suffix.
func TagFilterName(suffix string) string {
	return "tag:" + Key(suffix)
}

// TagValue reads a tag from the LVX Deploy namespace.
func TagValue(tagMap map[string]string, suffix string) string {
	if tagMap == nil {
		return ""
	}
	return strings.TrimSpace(tagMap[Key(suffix)])
}

// NormalizeTagKey qualifies bare suffix keys as lvx-deploy:*.
func NormalizeTagKey(key string) string {
	key = strings.TrimSpace(key)
	if key == "" {
		return key
	}
	if strings.HasPrefix(key, Prefix) {
		return key
	}
	return Key(key)
}
