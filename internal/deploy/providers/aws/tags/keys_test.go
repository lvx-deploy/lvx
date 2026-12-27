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

func TestTagValueRejectsDifferentNamespace(t *testing.T) {
	t.Parallel()
	m := map[string]string{"lvx:managed": "true", "lvx:project_id": "prj-test1234"}
	if TagValue(m, "managed") != "" {
		t.Fatal("unexpected managed tag from a different namespace")
	}
	if BelongsToDeployProject(m, "prj-test1234") {
		t.Fatal("unexpected project match from a different namespace")
	}
}

func TestTagFilterName(t *testing.T) {
	t.Parallel()
	if TagFilterName("managed") != "tag:lvx-deploy:managed" {
		t.Fatalf("got %q", TagFilterName("managed"))
	}
}
