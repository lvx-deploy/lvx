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

package ec2quota

import "testing"

func TestFamilyFromInstanceType(t *testing.T) {
	t.Parallel()

	cases := []struct {
		typ    string
		family Family
		ok     bool
		code   string
	}{
		{"g4dn.xlarge", FamilyGVT, true, quotaCodeGVT},
		{"g5.12xlarge", FamilyGVT, true, quotaCodeGVT},
		{"vt1.3xlarge", FamilyGVT, true, quotaCodeGVT},
		{"p5.48xlarge", FamilyP, true, quotaCodeP},
		{"c7i.large", FamilyStandard, true, quotaCodeStandard},
		{"c6in.4xlarge", FamilyStandard, true, quotaCodeStandard},
		{"inf2.xlarge", 0, false, ""},
		{"mac2.metal", 0, false, ""},
	}
	for _, tc := range cases {
		f, ok := FamilyFromInstanceType(tc.typ)
		if ok != tc.ok || f != tc.family {
			t.Errorf("FamilyFromInstanceType(%q) = (%v, %v), want (%v, %v)", tc.typ, f, ok, tc.family, tc.ok)
		}
		if ok && f.QuotaCode() != tc.code {
			t.Errorf("QuotaCode() for %q = %q, want %q", tc.typ, f.QuotaCode(), tc.code)
		}
	}
}

func TestConsoleURL(t *testing.T) {
	t.Parallel()

	got := ConsoleURL("us-west-1", FamilyGVT)
	want := "https://us-west-1.console.aws.amazon.com/servicequotas/home/services/ec2/quotas/L-DB2E81BA"
	if got != want {
		t.Fatalf("ConsoleURL = %q, want %q", got, want)
	}
}
