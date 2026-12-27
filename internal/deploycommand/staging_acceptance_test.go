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

package deploycommand

import "testing"

func TestStagingAcceptance(t *testing.T) {
	for _, tc := range []struct {
		selected, accepted string
		wantErr            bool
	}{
		{"c6in.4xlarge", "", false},
		{"c7i.4xlarge", "", false},
		{"c6i.4xlarge", "", true},
		{"c6i.4xlarge", "c6i.4xlarge", false},
		{"c6i.4xlarge", "c7i.4xlarge", true},
		{"c7i.4xlarge", "c6i.4xlarge", true},
		{"", "", true},
	} {
		err := validateStagingAcceptance(tc.selected, tc.accepted)
		if (err != nil) != tc.wantErr {
			t.Errorf("selected %q accepted %q: %v", tc.selected, tc.accepted, err)
		}
	}
}
