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
	"strings"
	"testing"

	"lvx-deploy/internal/id"
)

func TestServiceAWSResourceName(t *testing.T) {
	t.Parallel()
	const prj = "prj-vzfwgjd7"
	if got := ServiceAWSResourceName(prj, "srv-abc12345"); got != "lvx-prj-vzfwgjd7-srv-abc12345" {
		t.Fatalf("got %q", got)
	}
}

func TestServiceAWSResourceName_TargetGroupMaxLen(t *testing.T) {
	t.Parallel()
	prj := id.ProjectIDPrefix + "-" + "01234567"
	srv := id.ServiceIDPrefix + "-" + "01234567"
	name := ServiceAWSResourceName(prj, srv)
	if len(name) > 32 {
		t.Fatalf("target group name %q exceeds 32 chars (len=%d)", name, len(name))
	}
}

func TestProjectWorkerNames(t *testing.T) {
	t.Parallel()
	const prj, img = "prj-vzfwgjd7", "img-abc12345"
	if got := ProjectModelStagingWorkerName(prj); got != "lvx-prj-vzfwgjd7-model-staging" {
		t.Fatalf("ProjectModelStagingWorkerName = %q", got)
	}
	if got := ProjectImageBuildWorkerName(prj, img); got != "lvx-prj-vzfwgjd7-img-abc12345-build" {
		t.Fatalf("ProjectImageBuildWorkerName = %q", got)
	}
	if got := ProjectImageBuildSharedWorkerName(prj); got != "lvx-prj-vzfwgjd7-shared-build" {
		t.Fatalf("ProjectImageBuildSharedWorkerName = %q", got)
	}
}

func TestImageArtifactNames(t *testing.T) {
	t.Parallel()
	if got := ImageAMIName("prj-vzfwgjd7", "img-abc12345"); got != "lvx-deploy/prj-vzfwgjd7/img-abc12345" {
		t.Fatalf("ImageAMIName = %q", got)
	}
	if got := ImageRootSnapshotName("img-abc12345"); got != "lvx-img-abc12345-snapshot" {
		t.Fatalf("ImageRootSnapshotName = %q", got)
	}
}

func TestImageAMINameTag(t *testing.T) {
	t.Parallel()
	const bundle = "TinyLlama/TinyLlama-1.1B-Chat-v1.0/vllm@v0.27.1/x86_64"
	for _, tc := range []struct {
		name, bundle, want string
	}{
		{"bundle", bundle, bundle},
		{"trim whitespace", "  " + bundle + "\n", bundle},
		{"missing bundle", "", "lvx-deploy/prj-test/img-test"},
		{"blank bundle", " \n", "lvx-deploy/prj-test/img-test"},
		{"unicode limit", strings.Repeat("界", 257), strings.Repeat("界", 256)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := ImageAMINameTag("prj-test", "img-test", tc.bundle); got != tc.want {
				t.Fatalf("ImageAMINameTag = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestServiceIDFromAWSResourceName(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name string
		want string
	}{
		{"lvx-prj-vzfwgjd7-srv-abc12345", "srv-abc12345"},
		{"lvx-srv-abc12345", ""},
		{"lvx-srv-srv-abc12345", ""},
		{"lvx-srv-1", ""},
		{"lvx-prj-foo-model-staging", ""},
		{"", ""},
	}
	for _, tc := range cases {
		if got := ServiceIDFromAWSResourceName(tc.name); got != tc.want {
			t.Errorf("ServiceIDFromAWSResourceName(%q) = %q, want %q", tc.name, got, tc.want)
		}
	}
}
