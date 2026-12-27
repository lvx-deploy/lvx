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

package network

import (
	"testing"

	awstags "lvx-deploy/internal/deploy/providers/aws/tags"
)

func TestSecurityGroupBelongsToProjectForRevoke(t *testing.T) {
	projectID := "prj-test1234"
	base := map[string]string{
		awstags.KeyManaged:   "true",
		awstags.KeyProjectID: projectID,
	}

	t.Run("service SG may revoke ALB references", func(t *testing.T) {
		tags := cloneTagMap(base)
		tags[awstags.KeyComponent] = "service"
		if !securityGroupBelongsToProjectForRevoke(tags, projectID) {
			t.Fatal("expected service SG to allow reference revoke")
		}
	})

	t.Run("network SG delete tag set is stricter", func(t *testing.T) {
		tags := cloneTagMap(base)
		tags[awstags.KeyComponent] = "service"
		if hasRequiredDeleteTags(tags, projectID, projectID) {
			t.Fatal("service SG must not pass network delete guard")
		}
	})

	t.Run("foreign project denied", func(t *testing.T) {
		tags := cloneTagMap(base)
		tags[awstags.KeyComponent] = "service"
		tags[awstags.KeyProjectID] = "prj-other"
		if securityGroupBelongsToProjectForRevoke(tags, projectID) {
			t.Fatal("expected deny for other project")
		}
	})
}

func cloneTagMap(in map[string]string) map[string]string {
	out := make(map[string]string, len(in))
	for k, v := range in {
		out[k] = v
	}
	return out
}
