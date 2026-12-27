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

package repository

import (
	"os"
	"path/filepath"
	"testing"
)

func TestPurgeLocalProjectFiles(t *testing.T) {
	dir := t.TempDir()
	planPath := filepath.Join(dir, "lvx-plan.yaml")
	statePath := filepath.Join(dir, "lvx-state.yaml")
	if err := os.WriteFile(planPath, []byte("plan"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(statePath, []byte("state"), 0o644); err != nil {
		t.Fatal(err)
	}

	repo := NewWithPaths(planPath, statePath)
	if err := repo.PurgeLocalProjectFiles(); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{planPath, statePath} {
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			t.Fatalf("expected %s removed, stat err = %v", path, err)
		}
	}
	if err := repo.PurgeLocalProjectFiles(); err != nil {
		t.Fatalf("second purge should be idempotent: %v", err)
	}
}
