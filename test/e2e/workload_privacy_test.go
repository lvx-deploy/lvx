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

package e2e

import (
	"strings"
	"testing"
)

func TestWorkloadLogPrivacyNeverReturnsPrivateValues(t *testing.T) {
	private := "test-private-value"
	if err := validateWorkloadLogPrivacy("service ready", []string{private}); err != nil {
		t.Fatal(err)
	}
	for _, raw := range []string{"response " + private, "Authorization: secret", `{"client_ip":"127.0.0.1"}`} {
		err := validateWorkloadLogPrivacy(raw, []string{private})
		if err == nil || strings.Contains(err.Error(), private) {
			t.Fatalf("unexpected or unsafe error: %v", err)
		}
	}
}
