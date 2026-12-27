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

package defaults

import (
	"testing"

	"lvx-deploy/internal/id"
)

func TestRuntimePullThroughCacheRulePrefixWithinAWSLimit(t *testing.T) {
	t.Parallel()
	projectID := id.NewProjectID()
	rulePrefix := RuntimePullThroughCacheRulePrefix(projectID)
	if len(rulePrefix) > ECRPullThroughCacheRulePrefixMaxLen {
		t.Fatalf("rule prefix %q length %d exceeds AWS max %d", rulePrefix, len(rulePrefix), ECRPullThroughCacheRulePrefixMaxLen)
	}
	repoPrefix := RuntimePullThroughCachePrefix(projectID)
	if repoPrefix != rulePrefix {
		t.Fatalf("repo prefix %q must equal rule prefix %q; segments after the rule prefix are the upstream repository", repoPrefix, rulePrefix)
	}
}

func TestRuntimePullThroughCachePrefixRequiresProject(t *testing.T) {
	t.Parallel()
	prefix := RuntimePullThroughCacheRulePrefix("")
	if prefix != "" {
		t.Fatalf("expected no cache prefix without project, got %q", prefix)
	}
}
