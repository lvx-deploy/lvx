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

package cmd

import "testing"

func TestCleanupCommandWiring(t *testing.T) {
	for _, path := range [][]string{{"project", "audit"}, {"project", "prune"}, {"aws", "purge"}} {
		cmd, _, err := rootCmd.Find(path)
		if err != nil || cmd.Name() != path[1] || cmd.Parent().Name() != path[0] {
			t.Fatalf("command %v not found: %v", path, err)
		}
		if cmd.Annotations["lvx.project-mutation"] == "true" {
			t.Fatalf("%v unexpectedly requires a mutation session", path)
		}
	}
	for _, name := range []string{"audit", "prune"} {
		cmd, _, err := rootCmd.Find([]string{name})
		if err == nil && cmd.Name() == name {
			t.Fatalf("obsolete root command %s remains", name)
		}
	}
	cmd, _, _ := rootCmd.Find([]string{"project", "recover"})
	if cmd.Name() == "recover" {
		t.Fatal("obsolete project recovery command remains")
	}
}
