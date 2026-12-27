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

package project

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"lvx-deploy/internal/repository"
)

func TestInitWithoutAWSCredentials(t *testing.T) {
	dir := t.TempDir()
	planPath := filepath.Join(dir, "lvx-plan.yaml")
	statePath := filepath.Join(dir, "lvx-state.yaml")
	repo := repository.NewWithPaths(planPath, statePath)

	t.Setenv("AWS_ACCESS_KEY_ID", "")
	t.Setenv("AWS_SECRET_ACCESS_KEY", "")
	t.Setenv("AWS_SESSION_TOKEN", "")
	t.Setenv("AWS_PROFILE", "")

	creator := Creator{}
	plan := creator.CreateNew("demo", "local only", "us-west-2", "", nil, "", 0)
	if err := repo.WritePlan(plan); err != nil {
		t.Fatalf("WritePlan: %v", err)
	}

	if !repo.PlanExists() {
		t.Fatal("expected plan file to exist")
	}
	if repo.StateExists() {
		t.Fatal("init must not create state file")
	}

	got, err := repo.ReadPlan()
	if err != nil {
		t.Fatalf("ReadPlan: %v", err)
	}
	if got.Provider.AWS == nil || got.Provider.AWS.Region != "us-west-2" {
		t.Fatalf("unexpected provider: %#v", got.Provider.AWS)
	}
	if strings.TrimSpace(got.Provider.AWS.Profile) != "" {
		t.Fatalf("expected empty profile, got %q", got.Provider.AWS.Profile)
	}

	raw, err := os.ReadFile(planPath)
	if err != nil {
		t.Fatalf("ReadFile plan: %v", err)
	}
	body := string(raw)
	for _, forbidden := range []string{"account_id", "GetCallerIdentity", "sts:"} {
		if strings.Contains(body, forbidden) {
			t.Fatalf("plan file must not contain %q:\n%s", forbidden, body)
		}
	}
}
