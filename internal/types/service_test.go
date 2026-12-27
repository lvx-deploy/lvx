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

package types

import "testing"

func TestServiceDisplayName(t *testing.T) {
	t.Run("falls back to id", func(t *testing.T) {
		s := Service{ID: "srv-abc123"}
		if got := s.DisplayName(); got != "srv-abc123" {
			t.Fatalf("DisplayName() = %q, want srv-abc123", got)
		}
	})
	t.Run("uses name when set", func(t *testing.T) {
		s := Service{
			ID:   "srv-abc123",
			Plan: ServiceConfig{Name: "inference"},
		}
		if got := s.DisplayName(); got != "inference" {
			t.Fatalf("DisplayName() = %q, want inference", got)
		}
	})
}

func TestServiceLabel(t *testing.T) {
	t.Run("falls back to id", func(t *testing.T) {
		s := Service{ID: "srv-abc123"}
		if got := s.Label(); got != "srv-abc123" {
			t.Fatalf("Label() = %q, want srv-abc123", got)
		}
	})
	t.Run("includes name and id", func(t *testing.T) {
		s := Service{
			ID:   "srv-abc123",
			Plan: ServiceConfig{Name: "inference"},
		}
		if got := s.Label(); got != "inference (srv-abc123)" {
			t.Fatalf("Label() = %q, want inference (srv-abc123)", got)
		}
	})
}
