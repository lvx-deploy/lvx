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
	"context"
	"strings"
	"testing"
)

func TestWithKeyFlagValue(t *testing.T) {
	var opt WithKeyOption
	v := &withKeyFlagValue{option: &opt}

	if opt.Enabled() {
		t.Fatal("expected disabled by default")
	}

	if err := v.Set("true"); err != nil {
		t.Fatal(err)
	}
	if !opt.Enabled() || opt.ExplicitlyNamed() || opt.ExplicitName() != "" {
		t.Fatalf("bare --with-key: enabled=%v explicitlyNamed=%v name=%q", opt.Enabled(), opt.ExplicitlyNamed(), opt.ExplicitName())
	}

	opt = WithKeyOption{}
	v = &withKeyFlagValue{option: &opt}
	if err := v.Set("prod"); err != nil {
		t.Fatal(err)
	}
	if !opt.Enabled() || !opt.ExplicitlyNamed() || opt.ExplicitName() != "prod" {
		t.Fatalf("named --with-key: enabled=%v explicitlyNamed=%v name=%q", opt.Enabled(), opt.ExplicitlyNamed(), opt.ExplicitName())
	}
}

func TestValidateAddFlags_WithKeyNameFormat(t *testing.T) {
	v := &flagValidator{}
	errs := v.ValidateAddFlags(context.Background(), &EndpointAddOptions{
		WithKey: WithKeyOption{enabled: true, explicitName: "bad name", explicitlySet: true},
	})
	if len(errs) == 0 {
		t.Fatal("expected key name validation error")
	}
	if !strings.Contains(errs[0], "key") && !strings.Contains(strings.ToLower(errs[0]), "name") {
		t.Fatalf("unexpected error: %q", errs[0])
	}
}
