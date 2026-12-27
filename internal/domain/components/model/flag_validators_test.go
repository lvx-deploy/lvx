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

package model

import (
	"context"
	"strings"
	"testing"
)

func TestValidateAddFlags_RequiresModelRef(t *testing.T) {
	v := &flagValidator{}
	errs := v.ValidateAddFlags(context.Background(), &ModelAddOptions{})
	if len(errs) == 0 || !strings.Contains(errs[0], "required") {
		t.Fatalf("got %v", errs)
	}
}

func TestValidateEditFlags_RequiresAtLeastOneField(t *testing.T) {
	v := &flagValidator{}
	errs := v.ValidateEditFlags(context.Background(), &ModelEditOptions{})
	if len(errs) != 1 || !strings.Contains(errs[0], "at least one field") {
		t.Fatalf("got %v", errs)
	}
}
