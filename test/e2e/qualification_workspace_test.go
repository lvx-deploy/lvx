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
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"lvx-deploy/internal/defaults"
)

// Capture the original paths before a campaign redirects diagnostics to a batch or row.
func reportWorkloadPaths(t *testing.T, result string) {
	t.Helper()
	project := strings.TrimSpace(os.Getenv(EnvE2EAWSProjectDir))
	evidence := strings.TrimSpace(os.Getenv(EnvE2EAWSWorkloadEvidence))
	if project == "" || evidence == "" {
		t.Logf("Set %s and %s to locate the qualification files", EnvE2EAWSProjectDir, EnvE2EAWSWorkloadEvidence)
		return
	}
	if filepath.Base(evidence) == "evidence" {
		dir := filepath.Dir(evidence)
		if link, err := os.Readlink(filepath.Join(dir, "project")); err == nil && filepath.Join(dir, link) == project {
			project = filepath.Join(dir, "project")
		}
	}
	report := func(status string) {
		t.Logf("Qualification %s\n  Project  %s\n  Plan     %s\n  State    %s\n  Progress %s\n  Evidence %s",
			status, project, filepath.Join(project, defaults.PlanFileName), filepath.Join(project, defaults.StateFileName),
			filepath.Join(evidence, result), evidence)
	}
	report("starting")
	t.Cleanup(func() {
		switch {
		case t.Failed():
			report("failed")
		case t.Skipped():
			report("skipped")
		default:
			report("completed")
		}
	})
}

// A workspace is a private index, never a source of approval or deployment settings.
// Manually prepared projects still pass through the same live preflight.
func checkQualificationWorkspace(root, project, evidence, commit, mode string, specs []workloadMatrixSpec) error {
	dir := filepath.Dir(root)
	if filepath.Base(root) != "candidate" {
		return nil
	}
	data, err := os.ReadFile(filepath.Join(dir, "workspace.json"))
	if os.IsNotExist(err) {
		return nil
	}
	var index struct {
		Mode, Commit, Manifest, Project string
		ManifestHash                    string `json:"manifest_sha256"`
		Rows                            []string
	}
	if err != nil || json.Unmarshal(data, &index) != nil || len(specs) == 0 {
		return fmt.Errorf("cannot read qualification workspace index")
	}
	rows := make([]string, len(specs))
	for i, spec := range specs {
		rows[i] = spec.Row.ID
	}
	manifest, err := os.ReadFile(filepath.Join(dir, "manifest.json"))
	if err != nil || index.ManifestHash != fmt.Sprintf("%x", sha256.Sum256(manifest)) ||
		index.ManifestHash != specs[0].ManifestSHA256 || index.Manifest != filepath.Base(specs[0].ManifestPath) ||
		index.Commit != commit || index.Mode != mode || !slices.Equal(index.Rows, rows) {
		return fmt.Errorf("qualification workspace differs from the selected candidate, manifest, mode or rows")
	}
	target, err := os.Readlink(filepath.Join(dir, "project"))
	if err != nil || target != index.Project || !filepath.IsLocal(target) ||
		filepath.Join(dir, target) != project || filepath.Join(dir, "evidence") != evidence {
		return fmt.Errorf("qualification workspace differs from the selected project or evidence directory")
	}
	return nil
}

func TestQualificationWorkspace(t *testing.T) {
	dir := t.TempDir()
	root := filepath.Join(dir, "candidate")
	target := "candidate/.lvx-deploy/live/qualification"
	project := filepath.Join(dir, target)
	evidence := filepath.Join(dir, "evidence")
	for _, path := range []string{project, evidence} {
		if err := os.MkdirAll(path, 0700); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink(target, filepath.Join(dir, "project")); err != nil {
		t.Fatal(err)
	}
	env := campaignEnv(t)
	specs, _, err := loadSharedRows(func(k string) string { return env[k] })
	if err != nil {
		t.Fatal(err)
	}
	commit := env[envCampaignCommit]
	check := func() error {
		return checkQualificationWorkspace(root, project, evidence, commit, "campaign", specs)
	}
	if err := check(); err != nil {
		t.Fatalf("manual setup: %v", err)
	}
	data, err := os.ReadFile(specs[0].ManifestPath)
	if err != nil {
		t.Fatal(err)
	}
	write := func(name string, data []byte) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	write("manifest.json", data)
	write("workspace.json", []byte(fmt.Sprintf(`{"mode":"campaign","project":%q,"commit":%q,"rows":["general-g5","general-g6"],"manifest":"vllm-0.36.0.json","manifest_sha256":%q}`, target, commit, specs[0].ManifestSHA256)))
	if err := check(); err != nil {
		t.Fatal(err)
	}
	if err := validateLiveWorkspace(root, project, "id", "name"); err != nil {
		t.Fatal(err)
	}
	if err := validateCampaignEvidence(root, evidence); err != nil {
		t.Fatal(err)
	}
	if checkQualificationWorkspace(root, project, evidence, commit, "isolated", specs) == nil ||
		checkQualificationWorkspace(root, project, evidence, "other", "campaign", specs) == nil ||
		checkQualificationWorkspace(root, project, dir, commit, "campaign", specs) == nil ||
		checkQualificationWorkspace(root, root, evidence, commit, "campaign", specs) == nil {
		t.Fatal("accepted different workspace settings")
	}
	slices.Reverse(specs)
	if check() == nil {
		t.Fatal("accepted different row order")
	}
	slices.Reverse(specs)
	write("manifest.json", []byte("{}"))
	if check() == nil {
		t.Fatal("accepted changed manifest")
	}
}

type frozenIdentity struct {
	Schema                      int
	Runner, Candidate, Manifest string
	Binaries                    map[string]string
}

func checkFrozenRunner(t *testing.T, adapter, commit, manifest string) (frozenIdentity, error) {
	dir := filepath.Dir(adapter)
	var id frozenIdentity
	data, err := os.ReadFile(filepath.Join(dir, "identity.json"))
	if err != nil || json.Unmarshal(data, &id) != nil || id.Schema != 1 || id.Manifest != manifest || id.Candidate != commit {
		return id, fmt.Errorf("invalid frozen identity")
	}
	runner := execLiveProcessRunner{}
	rev, err := runner.Run(t.Context(), "git", "-C", adapter, "rev-parse", "HEAD")
	if err != nil || strings.TrimSpace(string(rev)) != id.Runner || checkLiveSourceClean(t.Context(), runner, adapter) != nil {
		return id, fmt.Errorf("changed runner checkout")
	}
	exe, err := os.Executable()
	if err != nil || exe != filepath.Join(dir, "workload.test") {
		return id, fmt.Errorf("unexpected runner executable")
	}
	for _, name := range []string{"workload.test", "lvx", "lvx-auth-linux-amd64"} {
		path := filepath.Join(dir, name)
		info, err := os.Lstat(path)
		if err != nil || !info.Mode().IsRegular() {
			return id, fmt.Errorf("missing frozen executable")
		}
		data, err := os.ReadFile(path)
		if err != nil || fmt.Sprintf("%x", sha256.Sum256(data)) != id.Binaries[name] {
			return id, fmt.Errorf("frozen executable changed")
		}
	}
	return id, nil
}
