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

package template

import (
	"strings"
	"testing"
)

func TestIAMStackYAMLEmbedded(t *testing.T) {
	t.Parallel()
	if strings.TrimSpace(IAMStackYAML) == "" {
		t.Fatal("IAMStackYAML is empty; check //go:embed aws-iam-bootstrap.yaml")
	}
	if !strings.Contains(IAMStackYAML, "LvxDeployAutomationRole") {
		t.Fatal("embedded template missing expected automation role resource")
	}
}

func TestIAMStackVersion(t *testing.T) {
	t.Parallel()
	if got := mustIAMStackVersion("Parameters:\n  BootstrapTemplateVersion:\n    Default: \"42\"\n"); got != "42" {
		t.Fatalf("version = %q, want 42", got)
	}
	for _, body := range []string{"", "Parameters: [", "Parameters:\n  BootstrapTemplateVersion:\n    Default: invalid\n", "Parameters:\n  BootstrapTemplateVersion:\n    Default: \"0\"\n"} {
		func() {
			defer func() {
				if recover() == nil {
					t.Errorf("expected invalid template %q to panic", body)
				}
			}()
			mustIAMStackVersion(body)
		}()
	}
}
