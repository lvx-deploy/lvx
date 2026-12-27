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

package types

import "testing"

func TestEndpointRequiresAuth(t *testing.T) {
	t.Parallel()

	if !((Endpoint{}).RequiresAuth()) {
		t.Fatal("default endpoint must require auth")
	}
	if !(Endpoint{Plan: EndpointConfig{RequireAuth: new(true)}}).RequiresAuth() {
		t.Fatal("RequireAuth=true must require auth")
	}
	if (Endpoint{Plan: EndpointConfig{RequireAuth: new(false)}}).RequiresAuth() {
		t.Fatal("RequireAuth=false must not require auth")
	}
}
