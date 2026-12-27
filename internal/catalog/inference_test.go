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

package catalog

import (
	"strings"
	"testing"
)

func TestBuildFixRequiresPinnedTargetAndEvidence(t *testing.T) {
	const base = `schema_version: 1
catalog_revision: 1
model_rules:
  - id: family
    name: Family
    architecture: Arch
    model_type: family
    text_model_type: text
    pipeline_tags: [image-text-to-text]
    runtime: vllm
    version: "0.34.0"
build_fixes:
`
	const fix = `  - id: scheduler
    model_rule: family
    repo_id: org/model
    revision: abc123
    runtime: vllm
    version: v0.34.0
    digest: sha256:example
    instance_type: g6.xlarge
    failure: mamba_cache
    inference:
      runtime_args:
        max-num-seqs: "64"
    recorded_at: 2026-11-26
    reason: Cache allocation failed.
`
	loadInferenceCatalog([]byte(base + fix))
	for name, entry := range map[string]string{
		"unknown rule":     strings.Replace(fix, "model_rule: family", "model_rule: unknown", 1),
		"duplicate ID":     strings.Replace(fix, "id: scheduler", "id: family", 1),
		"wrong release":    strings.Replace(fix, "v0.34.0", "v0.35.0", 1),
		"missing hardware": strings.Replace(fix, "instance_type: g6.xlarge", "", 1),
		"missing revision": strings.Replace(fix, "revision: abc123", "", 1),
		"missing digest":   strings.Replace(fix, "digest: sha256:example", "", 1),
		"missing date":     strings.Replace(fix, "recorded_at: 2026-11-26", "", 1),
		"missing reason":   strings.Replace(fix, "reason: Cache allocation failed.", "", 1),
		"family selector":  fix + "    parameters: 123\n",
	} {
		t.Run(name, func(t *testing.T) {
			defer func() {
				if recover() == nil {
					t.Fatal("invalid build fix accepted")
				}
			}()
			loadInferenceCatalog([]byte(base + entry))
		})
	}
}
