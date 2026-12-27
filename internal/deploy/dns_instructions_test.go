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

import "testing"

func TestDNSInstructionsComplete(t *testing.T) {
	if DNSInstructionsComplete(nil) {
		t.Fatal("nil should be incomplete")
	}
	if DNSInstructionsComplete(&EndpointDNSInstructions{RecordName: "_x.example.com"}) {
		t.Fatal("missing value should be incomplete")
	}
	if !DNSInstructionsComplete(&EndpointDNSInstructions{
		RecordName:  "_x.example.com",
		RecordValue: "_validate.acm-validations.aws",
	}) {
		t.Fatal("expected complete")
	}
}

func TestNormalizeDNSRecordField(t *testing.T) {
	if got := NormalizeDNSRecordField("_acm.api.example.com."); got != "_acm.api.example.com" {
		t.Fatalf("got %q", got)
	}
	if got := NormalizeDNSRecordField("  api.example.com  "); got != "api.example.com" {
		t.Fatalf("got %q", got)
	}
}
