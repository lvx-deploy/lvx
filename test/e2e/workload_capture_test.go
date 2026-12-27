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
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestWorkloadEvidenceIsPrivateAndRedactsKnownValues(t *testing.T) {
	evidence := t.TempDir()
	project := t.TempDir()
	if err := os.Chmod(evidence, 0700); err != nil {
		t.Fatal(err)
	}
	if err := validateWorkloadEvidenceDirectory(evidence); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(project, "lvx-plan.yaml"), []byte("value: fixture-private-token\n"), 0600); err != nil {
		t.Fatal(err)
	}
	runner := livePreflightProcessFunc(func(_ context.Context, _ string, args ...string) ([]byte, error) {
		if len(args) > 1 && args[1] == "describe-log-groups" {
			return []byte(`["/lvx-deploy/prj-test1234/image-build","/lvx-deploy/prj-test1234/model-staging"]`), nil
		}
		return []byte(`{"events":[{"message":"fixture-private-token"}]}`), nil
	})
	scope := liveInventoryScope{ProjectID: "prj-test1234", Region: "us-west-2", Profile: "qualification-test"}
	if err := captureWorkloadEvidence(context.Background(), runner, scope, project, evidence, 1, "fixture", "", time.Now(), []string{"fixture-private-token"}, nil); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"lvx-plan.yaml", "image-build.json", "model-staging.json"} {
		path := filepath.Join(evidence, "001", name)
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		info, err := os.Stat(path)
		if err != nil || info.Mode().Perm()&0077 != 0 || strings.Contains(string(data), "fixture-private-token") {
			t.Fatalf("unsafe evidence file %s", name)
		}
	}
	if validateWorkloadEvidenceDirectory(evidence) == nil {
		t.Fatal("nonempty evidence directory must not be reused")
	}
}
