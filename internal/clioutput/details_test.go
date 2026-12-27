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

package clioutput

import "testing"

func TestDetailLines(t *testing.T) {
	if got := DetailLines("only"); got != "only" {
		t.Fatalf("single line = %q", got)
	}

	want := "Endpoint %s\n    No hostname was provided\n    Add --%s <domain>"
	got := DetailLines(
		"Endpoint %s",
		"No hostname was provided",
		"Add --%s <domain>",
	)
	if got != want {
		t.Fatalf("DetailLines() = %q, want %q", got, want)
	}

	wantBlank := "Before:\n\n      export %s=token"
	gotBlank := DetailLines("Before:", "", "  export %s=token")
	if gotBlank != wantBlank {
		t.Fatalf("blank continuation = %q, want %q", gotBlank, wantBlank)
	}
}

func TestPlainMultilineDetails(t *testing.T) {
	encoded := DetailLines(
		"Estimated model weight size is 51.7 GiB.",
		"",
		"Consider an instance type with greater GPU capacity, such as g5.12xlarge.",
	)
	got := PlainMultilineDetails(encoded)
	want := "Estimated model weight size is 51.7 GiB.\n\nConsider an instance type with greater GPU capacity, such as g5.12xlarge."
	if got != want {
		t.Fatalf("PlainMultilineDetails() = %q, want %q", got, want)
	}
}

func TestPlanNextStepHintsArePeerLines(t *testing.T) {
	review := DefaultMessageRegistry.Get(InfoPlanReviewHint)
	if review.Details != "Run `lvx plan` to review your planned changes" {
		t.Fatalf("InfoPlanReviewHint details mismatch: %q", review.Details)
	}
	deploy := DefaultMessageRegistry.Get(InfoPlanDeployHint)
	if deploy.Details != "Run `lvx deploy` to deploy those changes to your cloud" {
		t.Fatalf("InfoPlanDeployHint details mismatch: %q", deploy.Details)
	}
}
