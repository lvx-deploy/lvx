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

package command

import (
	"strings"
	"testing"

	"lvx-deploy/internal/clioutput/styles"
	"lvx-deploy/internal/types/common"
)

func TestFormatDependencyTree_BranchGlyphs(t *testing.T) {
	root := &DependencyNode{
		ComponentKind: common.ComponentKindImage,
		ComponentID:   "img-1",
		ComponentName: "bundle-a",
		Children: []*DependencyNode{
			{
				ComponentKind: common.ComponentKindService,
				ComponentID:   "srv-1",
				ComponentName: "api",
				Children: []*DependencyNode{
					{
						ComponentKind: common.ComponentKindEndpoint,
						ComponentID:   "ept-1",
						ComponentName: "public",
					},
				},
			},
			{
				ComponentKind: common.ComponentKindService,
				ComponentID:   "srv-2",
				ComponentName: "batch",
			},
		},
	}

	got := formatDependencyTree(root, styles.New(false))
	for _, want := range []string{
		"image: bundle-a (img-1)",
		"service: api (srv-1)",
		"endpoint: public (ept-1)",
		"service: batch (srv-2)",
		"├──",
		"└──",
	} {
		if !strings.Contains(got, want) {
			t.Fatalf("missing %q in:\n%s", want, got)
		}
	}
	if strings.Contains(got, "\x1b[") {
		t.Fatalf("expected plain tree without ANSI:\n%s", got)
	}
}
