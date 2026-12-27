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

import "testing"

func TestBuildLvxTagMapCoreTags(t *testing.T) {
	t.Parallel()
	m := BuildLvxTagMap(Context{ProjectID: "prj-test1234", Component: "service", ComponentID: "srv-abc12345", Resource: "asg"})
	if m[KeyManaged] != "true" {
		t.Fatalf("managed tag = %q", m[KeyManaged])
	}
	if m[KeyProjectID] != "prj-test1234" {
		t.Fatalf("project_id tag = %q", m[KeyProjectID])
	}
	if m[Key("service_id")] != "srv-abc12345" {
		t.Fatalf("service_id tag = %q", m[Key("service_id")])
	}
	if _, ok := m[Key("product")]; ok {
		t.Fatalf("unexpected product tag %q", m[Key("product")])
	}
}

func TestBelongsToDeployProject(t *testing.T) {
	t.Parallel()
	pid := "prj-test1234"
	base := map[string]string{KeyManaged: "true", KeyProjectID: pid}
	if !BelongsToDeployProject(base, pid) {
		t.Fatal("expected deploy project match")
	}
	unrecognized := map[string]string{"lvx:managed": "true", "lvx:project_id": pid}
	if BelongsToDeployProject(unrecognized, pid) {
		t.Fatal("unexpected match outside the LVX Deploy namespace")
	}
	wrongProject := map[string]string{KeyManaged: "true", KeyProjectID: "prj-other1234"}
	if BelongsToDeployProject(wrongProject, pid) {
		t.Fatal("expected project_id mismatch to fail")
	}
}
