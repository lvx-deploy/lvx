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

package state

import (
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

func TestWorkerInfra_YAMLEmptyUnconfigured(t *testing.T) {
	data, err := yaml.Marshal(WorkerInfra{})
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	got := strings.TrimSpace(string(data))
	if got != "{}" {
		t.Fatalf("marshal empty worker infra = %q, want {}", got)
	}

	incomplete := []byte(`iam_role_name: ""
instance_profile_name: ""
security_group_id: ""`)
	var w WorkerInfra
	if err := yaml.Unmarshal(incomplete, &w); err != nil {
		t.Fatalf("unmarshal incomplete empty strings: %v", err)
	}
	if w.Configured() {
		t.Fatal("incomplete empty strings should not count as configured")
	}
}

func TestProviderAWS_YAMLEmptyWorkerInfraBlocks(t *testing.T) {
	data, err := yaml.Marshal(ProviderAWS{})
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	got := string(data)
	for _, want := range []string{"model_worker_infra: {}", "image_build_worker_infra: {}"} {
		if !strings.Contains(got, want) {
			t.Fatalf("marshal provider aws = %q, want substring %q", got, want)
		}
	}
}
