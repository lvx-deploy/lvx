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

package defaults

import (
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// awsResourceNameLiteral matches quoted lvx-* strings (caller filters lvx-deploy product paths).
var awsResourceNameLiteral = regexp.MustCompile(`"lvx-[a-z0-9][^"]*"`)

func TestAWSResourceNames_NoAdHocLiteralsInDeployAWS(t *testing.T) {
	root := moduleRoot(t)
	scanRoot := filepath.Join(root, "internal", "deploy", "providers", "aws")

	allowedBasenames := map[string]struct{}{
		"edge_waf.go":                  {}, // WAF rule names
		"create_iam.go":                {}, // inline IAM policy names
		"scaling.go":                   {}, // ASG scaling policy name
		"create_asg_scaling_policy.go": {},
		"model_staging.go":             {}, // inline worker policy names
		"image_build.go":               {},
		"create_lt_userdata.go":        {}, // docker container lvx-srv
		"image_build_destination.go":   {},
		"auth_reload.go":               {}, // SSM comment text
		"image_build_lvx_auth.go":      {}, // S3 metadata keys for lvx-auth binary
		"audit_discovery.go":           {}, // userdata marker strings
	}

	err := filepath.WalkDir(scanRoot, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		if !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		if filepath.Base(path) == "names.go" {
			return nil
		}
		if _, ok := allowedBasenames[filepath.Base(path)]; ok {
			return nil
		}

		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		for _, match := range awsResourceNameLiteral.FindAll(data, -1) {
			s := string(match)
			if strings.HasPrefix(s, `"lvx-deploy`) {
				continue
			}
			rel, _ := filepath.Rel(root, path)
			t.Errorf("%s: ad-hoc %s AWS name literal; use internal/defaults or network/names.go helpers", rel, s)
			break
		}
		return nil
	})
	if err != nil {
		t.Fatalf("walk: %v", err)
	}
}

func moduleRoot(t *testing.T) string {
	t.Helper()
	dir, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			t.Fatal("go.mod not found")
		}
		dir = parent
	}
}
