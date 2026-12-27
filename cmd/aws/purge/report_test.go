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

package purge

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestDefaultPurgeReportLocationAndUniqueness(t *testing.T) {
	home := t.TempDir()
	lookup := func() (string, error) { return home, nil }
	var paths []string
	for i := 0; i < 2; i++ {
		f, path, err := createPurgeReportWithHome("prj-test1234", lookup)
		if err != nil {
			t.Fatal(err)
		}
		if err := f.Close(); err != nil {
			t.Fatal(err)
		}
		paths = append(paths, path)
		if !filepath.IsAbs(path) || filepath.Dir(path) != filepath.Join(home, ".lvx-deploy", "purge") || !strings.HasPrefix(filepath.Base(path), "lvx-purge-prj-test1234-") || !strings.HasSuffix(path, ".jsonl") {
			t.Fatalf("unexpected path %q", path)
		}
		if runtime.GOOS != "windows" {
			for _, item := range []struct {
				path string
				mode os.FileMode
			}{{path, 0600}, {filepath.Dir(path), 0700}, {filepath.Join(home, ".lvx-deploy"), 0700}} {
				info, err := os.Stat(item.path)
				if err != nil {
					t.Fatal(err)
				}
				if info.Mode().Perm() != item.mode {
					t.Errorf("%s mode %o, want %o", item.path, info.Mode().Perm(), item.mode)
				}
			}
		}
	}
	if paths[0] == paths[1] {
		t.Fatal("default reports must be unique")
	}
}

func TestDefaultReportFailsWithoutUsableHome(t *testing.T) {
	sentinel := errors.New("no home")
	if _, _, err := createPurgeReportWithHome("prj-test1234", func() (string, error) { return "", sentinel }); !errors.Is(err, sentinel) {
		t.Fatalf("expected home error: %v", err)
	}
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, ".lvx-deploy"), []byte("file"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, _, err := createPurgeReportWithHome("prj-test1234", func() (string, error) { return dir, nil }); err == nil {
		t.Fatal("expected directory failure")
	}
}
