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

package common

import "testing"

func TestParseNATMode(t *testing.T) {
	got, err := ParseNATMode("per_az")
	if err != nil || got != NATModePerAZ {
		t.Fatalf("ParseNATMode(per_az) = %q, %v", got, err)
	}
	if _, err := ParseNATMode("ha"); err == nil {
		t.Fatal("expected error for invalid mode")
	}
	if got := NATModeOrDefault(""); got != NATModeSingle {
		t.Fatalf("NATModeOrDefault empty = %q", got)
	}
}

func TestNATGatewayCount(t *testing.T) {
	if got := NATGatewayCount(NATModeSingle, 2); got != 1 {
		t.Fatalf("single with 2 zones = %d, want 1", got)
	}
	if got := NATGatewayCount(NATModePerAZ, 2); got != 2 {
		t.Fatalf("per_az with 2 zones = %d, want 2", got)
	}
}
