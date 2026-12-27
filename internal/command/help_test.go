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

import "testing"

func TestIndefiniteArticle(t *testing.T) {
	tests := map[string]string{
		"image":       "an",
		"service":     "a",
		"endpoint":    "an",
		"API key":     "an",
		"model asset": "a",
	}
	for phrase, want := range tests {
		if got := IndefiniteArticle(phrase); got != want {
			t.Errorf("IndefiniteArticle(%q) = %q, want %q", phrase, got, want)
		}
	}
}
