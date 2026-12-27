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

func TestEndpointAuthYAML(t *testing.T) {
	for _, tc := range []struct {
		name, input string
		auth, fail  bool
	}{
		{"omitted", "id: ept-1\n", true, false},
		{"unknown public true", "id: ept-1\npublic: true\n", false, true},
		{"unknown public false", "id: ept-1\npublic: false\n", false, true},
		{"new true", "id: ept-1\nrequire_auth: true\n", true, false},
		{"new false", "id: ept-1\nrequire_auth: false\n", false, false},
		{"both", "id: ept-1\npublic: true\nrequire_auth: false\n", false, true},
		{"null", "id: ept-1\nrequire_auth: null\n", false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var endpoint Endpoint
			err := yaml.Unmarshal([]byte(tc.input), &endpoint)
			if tc.fail {
				if err == nil {
					t.Fatal("expected error")
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if endpoint.ID != "ept-1" || endpoint.RequiresAuth() != tc.auth {
				t.Fatalf("decoded endpoint: %+v", endpoint)
			}
			data, err := yaml.Marshal(endpoint)
			if err != nil {
				t.Fatal(err)
			}
			if strings.Contains(string(data), "public:") {
				t.Fatalf("incomplete field persisted: %s", data)
			}
			var roundtrip Endpoint
			if err := yaml.Unmarshal(data, &roundtrip); err != nil {
				t.Fatal(err)
			}
			if roundtrip.RequiresAuth() != tc.auth {
				t.Fatalf("roundtrip changed auth: %s", data)
			}
		})
	}
}
