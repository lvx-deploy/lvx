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

package cloudbootstrap

import (
	"errors"
	"strings"
	"testing"
)

func TestFormatAutomationRoleAssumeError(t *testing.T) {
	t.Parallel()

	base := errors.Join(ErrAutomationRoleAssume, errors.New("AccessDenied"))
	got := FormatAutomationRoleAssumeError(base, []string{"arn:aws:iam::111122223333:role/TeamOperators"})
	if !errors.Is(got, ErrAutomationRoleAssume) {
		t.Fatalf("expected ErrAutomationRoleAssume, got %v", got)
	}
	msg := got.Error()
	for _, want := range []string{
		"arn:aws:iam::111122223333:role/TeamOperators",
		"SSO access",
	} {
		if !strings.Contains(msg, want) {
			t.Fatalf("message missing %q: %s", want, msg)
		}
	}
}
