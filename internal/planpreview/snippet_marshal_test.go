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

package planpreview

import (
	"strings"
	"testing"

	"lvx-deploy/internal/types/plan"

	"gopkg.in/yaml.v3"
)

func TestNetworkFoundationSnippet_OmitsEdge(t *testing.T) {
	enabled := true
	snip := NetworkFoundationSnippet(plan.NetworkFoundation{
		Enabled:   &enabled,
		Cidr:      plan.DefaultNetworkCIDR,
		ZoneCount: 3,
	})
	out, err := yaml.Marshal(snip)
	if err != nil {
		t.Fatal(err)
	}
	text := string(out)
	if strings.Contains(text, "edge:") {
		t.Fatalf("expected no edge in snippet, got:\n%s", text)
	}
	if !strings.Contains(text, "foundation:") {
		t.Fatalf("expected foundation in snippet, got:\n%s", text)
	}
}

func TestCredentialsDockerHubEntry_OmitsHuggingFace(t *testing.T) {
	snip := CredentialsDockerHubEntry(plan.DockerHubCredentials{Username: "alice"})
	out, err := yaml.Marshal(snip)
	if err != nil {
		t.Fatal(err)
	}
	text := string(out)
	if strings.Contains(text, "hugging_face:") {
		t.Fatalf("expected no hugging_face in snippet, got:\n%s", text)
	}
	if !strings.Contains(text, "docker_hub:") {
		t.Fatalf("expected docker_hub in snippet, got:\n%s", text)
	}
}
