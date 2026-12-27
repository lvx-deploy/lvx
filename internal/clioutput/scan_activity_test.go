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

func TestPostTeardownOperatorCredentialsLine(t *testing.T) {
	want := "Automation role removed; using operator credentials for the teardown scan" + ProgressEllipsis
	if got := PostTeardownOperatorCredentialsLine(); got != want {
		t.Fatalf("line = %q, want %q", got, want)
	}
}
