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

package awsregion

import "testing"

func TestValidate(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		region  string
		wantErr bool
	}{
		{"us-east-1", false},
		{"ap-southeast-1", false},
		{"not-a-region", true},
		{"us-west-2222", true},
		{"US-EAST-1", true},
	} {
		err := Validate(tc.region)
		if tc.wantErr && err == nil {
			t.Fatalf("Validate(%q) expected error", tc.region)
		}
		if !tc.wantErr && err != nil {
			t.Fatalf("Validate(%q): %v", tc.region, err)
		}
	}
}
