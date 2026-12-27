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

package validation

import (
	"strings"
	"testing"
)

func TestNormalizeComponentName(t *testing.T) {
	if got := NormalizeComponentName("  My-Service  "); got != "my-service" {
		t.Fatalf("got %q", got)
	}
}

func TestPrepareServiceNameUnderscore(t *testing.T) {
	got, err := PrepareServiceName("tiny_llama_v1")
	if err != nil {
		t.Fatal(err)
	}
	if got != "tiny_llama_v1" {
		t.Fatalf("got %q", got)
	}
}

func TestPrepareServiceNameUppercaseFold(t *testing.T) {
	got, err := PrepareServiceName("Tiny-Q-Srv")
	if err != nil {
		t.Fatal(err)
	}
	if got != "tiny-q-srv" {
		t.Fatalf("got %q", got)
	}
}

func TestServiceNameMaxLenCompanionKeyHeadroom(t *testing.T) {
	base := strings.Repeat("a", nameMaxLenCompanionBase)
	if _, err := PrepareServiceName(base); err != nil {
		t.Fatalf("max base name: %v", err)
	}
	if err := DerivedCompanionKeyNameFormat(base); err != nil {
		t.Fatalf("derived key: %v", err)
	}
	long := strings.Repeat("a", nameMaxLenCompanionBase+1)
	if _, err := PrepareServiceName(long); err == nil {
		t.Fatal("expected length error")
	}
}

func TestPrepareKeyNameMaxLen(t *testing.T) {
	name := strings.Repeat("b", nameMaxLen)
	if _, err := PrepareKeyName(name); err != nil {
		t.Fatalf("max key name: %v", err)
	}
	if _, err := PrepareKeyName(strings.Repeat("b", nameMaxLen+1)); err == nil {
		t.Fatal("expected length error")
	}
}

func TestNameFormatRejectsTrailingUnderscore(t *testing.T) {
	if _, err := PrepareModelName("abc_"); err == nil {
		t.Fatal("expected trailing underscore to fail")
	}
}

func TestProjectNameReserved(t *testing.T) {
	if _, err := PrepareProjectName("test"); err == nil {
		t.Fatal("expected reserved name error")
	}
}

func TestIsCanonicalModelName(t *testing.T) {
	if !IsCanonicalModelName("my-model") {
		t.Fatal("expected canonical name")
	}
	if IsCanonicalModelName("My-Model") {
		t.Fatal("uppercase must not count as syntactic name before normalization")
	}
}
