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

package endpoint

import (
	"reflect"
	"testing"
)

func TestPathPatternsForPrefix(t *testing.T) {
	tests := []struct {
		in   string
		want []string
	}{
		{in: "/", want: []string{"/*"}},
		{in: "", want: []string{"/*"}},
		{in: "/embeddings", want: []string{"/embeddings", "/embeddings/*"}},
		{in: "/v1/", want: []string{"/v1", "/v1/*"}},
	}
	for _, tt := range tests {
		got := pathPatternsForPrefix(tt.in)
		if !reflect.DeepEqual(got, tt.want) {
			t.Fatalf("pathPatternsForPrefix(%q)=%v, want %v", tt.in, got, tt.want)
		}
	}
}

func TestPathSpecificity(t *testing.T) {
	if pathSpecificity("/") != 0 {
		t.Fatalf("root specificity want 0")
	}
	if pathSpecificity("/embeddings") <= pathSpecificity("/") {
		t.Fatalf("non-root should be more specific than root")
	}
	if pathSpecificity("/embeddings") <= pathSpecificity("/v1") {
		t.Fatalf("longer path should be more specific")
	}
}
