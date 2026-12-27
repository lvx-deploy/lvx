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

package preflight

import "testing"

func TestCheckOperatorAccess(t *testing.T) {
	t.Parallel()

	teamRole := "arn:aws:iam::111122223333:role/aws-reserved/sso.amazonaws.com/AWSReservedSSO_Team_abc"

	got := checkOperatorAccess(teamRole, []string{teamRole})
	if got.Status != "OK" {
		t.Fatalf("status = %q, want OK", got.Status)
	}

	got = checkOperatorAccess("arn:aws:iam::111122223333:role/Other", []string{teamRole})
	if got.Status != "FAIL" || got.Fix == "" {
		t.Fatalf("status = %q, fix empty = %v", got.Status, got.Fix == "")
	}

	got = checkOperatorAccess(teamRole, nil)
	if got.Status != "SKIP" {
		t.Fatalf("status = %q, want SKIP", got.Status)
	}
}

func TestCheckOperatorAccess_MultipleTrustedRoles(t *testing.T) {
	t.Parallel()

	roleA := "arn:aws:iam::111122223333:role/TeamA"
	roleB := "arn:aws:iam::111122223333:role/TeamB"

	got := checkOperatorAccess(roleB, []string{roleA, roleB})
	if got.Status != "OK" {
		t.Fatalf("status = %q, want OK", got.Status)
	}
}

func TestCheckOperatorRoleConfig(t *testing.T) {
	t.Parallel()

	teamRole := "arn:aws:iam::111122223333:role/aws-reserved/sso.amazonaws.com/AWSReservedSSO_Team_abc"

	got := checkOperatorRoleConfig([]string{teamRole}, []string{teamRole})
	if got.Status != "OK" {
		t.Fatalf("status = %q, want OK", got.Status)
	}

	got = checkOperatorRoleConfig([]string{teamRole}, []string{"arn:aws:iam::111122223333:role/Other"})
	if got.Status != "WARN" {
		t.Fatalf("status = %q, want WARN", got.Status)
	}

	got = checkOperatorRoleConfig(nil, []string{teamRole})
	if got.Status != "SKIP" {
		t.Fatalf("status = %q, want SKIP", got.Status)
	}
}
