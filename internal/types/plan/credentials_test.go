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

package plan

import (
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

func TestDefaultCredentials(t *testing.T) {
	creds := DefaultCredentials()
	if creds.DockerHub.Configured() || creds.HuggingFace.Configured() {
		t.Fatal("expected unconfigured credential blocks")
	}
}

func TestEmptyDockerHubCredentials_YAMLOmitsUsername(t *testing.T) {
	out, err := yaml.Marshal(struct {
		DockerHub DockerHubCredentials `yaml:"docker_hub"`
	}{DockerHub: EmptyDockerHubCredentials()})
	if err != nil {
		t.Fatal(err)
	}
	text := string(out)
	if strings.Contains(text, "username:") {
		t.Fatalf("expected empty docker_hub without username key, got:\n%s", text)
	}
	if !strings.Contains(text, "docker_hub: {}") {
		t.Fatalf("expected docker_hub: {}, got:\n%s", text)
	}
}
