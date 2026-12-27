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

package deploy

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"lvx-deploy/internal/types/plan"
)

func TestRequiredLvxAuthArchitectures(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		arches []string
		want   []string
	}{
		{name: "v0.1 x86 only", arches: []string{"x86_64", "x86_64"}, want: []string{"amd64"}},
		{name: "Go architecture alias", arches: []string{"amd64"}, want: []string{"amd64"}},
		{name: "future arm compatibility", arches: []string{"arm64", "aarch64"}, want: []string{"arm64"}},
		{name: "mixed deterministic order", arches: []string{"arm64", "x86_64"}, want: []string{"amd64", "arm64"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			images := make([]plan.Image, 0, len(tt.arches))
			for i, architecture := range tt.arches {
				images = append(images, plan.Image{
					Component: plan.Component{ID: fmt.Sprintf("img-%d", i)},
					Resolved:  &plan.ImageResolution{Architecture: architecture},
				})
			}
			got, err := RequiredLvxAuthArchitectures(images)
			if err != nil {
				t.Fatal(err)
			}
			if !slices.Equal(got, tt.want) {
				t.Fatalf("architectures = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestRequiredLvxAuthArchitecturesRejectsMissingOrUnknown(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name  string
		image plan.Image
		want  string
	}{
		{
			name:  "missing resolution",
			image: plan.Image{Component: plan.Component{ID: "img-missing"}},
			want:  "no resolved CPU architecture",
		},
		{
			name: "empty architecture",
			image: plan.Image{
				Component: plan.Component{ID: "img-empty"},
				Resolved:  &plan.ImageResolution{},
			},
			want: "no resolved CPU architecture",
		},
		{
			name: "unknown architecture",
			image: plan.Image{
				Component: plan.Component{ID: "img-other", Name: "other"},
				Resolved:  &plan.ImageResolution{Architecture: "riscv64"},
			},
			want: `other (img-other) has unsupported CPU architecture "riscv64"`,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			_, err := RequiredLvxAuthArchitectures([]plan.Image{tt.image})
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("error = %v, want containing %q", err, tt.want)
			}
		})
	}
}
