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
	"lvx-deploy/internal/defaults"
	plantypes "lvx-deploy/internal/types/plan"
	"os"
	"path/filepath"
	"testing"
)

func planWithProfile(profile string) plantypes.Project {
	return plantypes.Project{
		ID: "prj-1",
		Provider: plantypes.Provider{
			AWS: &plantypes.ProviderAWS{Region: "us-west-1", Profile: profile},
		},
	}
}

func TestResolveAWSProfile(t *testing.T) {
	t.Run("plan profile", func(t *testing.T) {
		t.Setenv("AWS_PROFILE", "")
		got := ResolveAWSProfile(planWithProfile("from-plan"))
		if got != "from-plan" {
			t.Fatalf("got %q, want from-plan", got)
		}
	})

	t.Run("env fallback", func(t *testing.T) {
		t.Setenv("AWS_PROFILE", "from-env")
		got := ResolveAWSProfile(planWithProfile(""))
		if got != "from-env" {
			t.Fatalf("got %q, want from-env", got)
		}
	})

	t.Run("local overrides plan", func(t *testing.T) {
		dir := t.TempDir()
		if err := os.MkdirAll(filepath.Join(dir, defaults.LocalConfigDir), 0o755); err != nil {
			t.Fatal(err)
		}
		localPath := filepath.Join(dir, defaults.LocalConfigRelPath)
		if err := os.WriteFile(localPath, []byte("profile: from-local\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		t.Chdir(dir)
		t.Setenv("AWS_PROFILE", "from-env")

		got := ResolveAWSProfile(planWithProfile("from-plan"))
		if got != "from-local" {
			t.Fatalf("got %q, want from-local", got)
		}
	})

}

func TestReadLocalAWSProfile_missingFile(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	if got := ReadLocalAWSProfile(); got != "" {
		t.Fatalf("got %q, want empty", got)
	}
}
