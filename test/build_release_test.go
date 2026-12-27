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

package test

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// Use a disposable Git repository and the real version package without rebuilding
// the AWS SDK just to exercise tag selection and linker flags.
func TestReleaseBuild(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("release script requires a Unix shell")
	}
	root := t.TempDir()
	for _, dir := range []string{"internal/version", "internal/defaults", "internal/lvxauth/build"} {
		if err := os.CopyFS(filepath.Join(root, dir), os.DirFS(filepath.Join("..", dir))); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range []string{".gitignore", "go.mod", "scripts/build-release.sh", "scripts/release-notices/main.go"} {
		data, err := os.ReadFile(filepath.Join("..", name))
		if err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(filepath.Dir(filepath.Join(root, name)), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(root, name), data, 0644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.MkdirAll(filepath.Join(root, "cmd/lvx-auth"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "cmd/lvx-auth/main.go"), []byte("package main\nfunc main() {}\n"), 0644); err != nil {
		t.Fatal(err)
	}
	const main = `package main
import (
    "bytes"
    "context"
    "crypto/sha256"
    "debug/elf"
    "fmt"
    "os"
    "lvx-deploy/internal/lvxauth/build"
    "lvx-deploy/internal/version"
)
func main() {
    if os.Args[1] == "version" {
        fmt.Print(version.GetInfo().String())
        return
    }
    if err := build.Verify([]string{"amd64"}); err != nil { panic(err) }
    if build.Verify([]string{"amd64", "arm64"}) == nil { panic("unexpected ARM sidecar") }
    data, err := build.Binary(context.Background(), "amd64")
    if err != nil { panic(err) }
    f, err := elf.NewFile(bytes.NewReader(data))
    if err != nil || f.Machine != elf.EM_X86_64 { panic("wrong sidecar target") }
    fmt.Printf("%x", sha256.Sum256(data))
    data[0] ^= 1
    if build.Verify([]string{"amd64"}) == nil { panic("corrupt sidecar accepted") }
}
`
	if err := os.WriteFile(filepath.Join(root, "main.go"), []byte(main), 0644); err != nil {
		t.Fatal(err)
	}

	run := func(wantFailure string, args ...string) string {
		t.Helper()
		cmd := exec.Command(args[0], args[1:]...)
		cmd.Dir = root
		for _, entry := range cmd.Environ() {
			if !strings.HasPrefix(entry, "GIT_") {
				cmd.Env = append(cmd.Env, entry)
			}
		}
		cmd.Env = append(cmd.Env, "GIT_CONFIG_GLOBAL="+os.DevNull, "GIT_CONFIG_NOSYSTEM=1")
		out, err := cmd.CombinedOutput()
		if (err != nil) != (wantFailure != "") || !strings.Contains(string(out), wantFailure) {
			t.Fatalf("%v: %v, expected failure %q\n%s", args, err, wantFailure, out)
		}
		return strings.TrimSpace(string(out))
	}
	run("", "git", "init", "-q")
	run("", "git", "add", ".")
	run("", "git", "-c", "user.name=Test", "-c", "user.email=test@example.invalid", "commit", "-qm", "fixture")
	commit := run("", "git", "rev-parse", "HEAD")
	const script = "scripts/build-release.sh"
	const tagError = "Expected exactly one vMAJOR.MINOR.PATCH tag"
	run(tagError, "bash", script)
	run("", "git", "tag", "v01.2.3")
	run(tagError, "bash", script)
	run("", "git", "tag", "-d", "v01.2.3")
	run("", "git", "-c", "user.name=Test", "-c", "user.email=test@example.invalid", "tag", "-a", "v1.2.3", "-m", "release")
	result := run("", "bash", script)
	bin := filepath.Join(root, "dist", "v1.2.3", runtime.GOOS+"-"+runtime.GOARCH, "lvx")
	notices, err := os.ReadFile(filepath.Join(filepath.Dir(bin), "THIRD_PARTY_NOTICES.txt"))
	if err != nil || !strings.Contains(string(notices), "The Go Authors") || strings.Contains(string(notices), root) {
		t.Fatalf("missing Go attribution or leaked a build path in the notices: %v", err)
	}
	report := run("", bin, "version")
	if !strings.Contains(report, "Version:    1.2.3\nCommit:     "+commit[:8]+"\n") || strings.Contains(report, "unknown") {
		t.Fatalf("unexpected release metadata:\n%s", report)
	}
	if _, err := os.Stat(filepath.Join(root, "internal/lvxauth/build/bundle")); !os.IsNotExist(err) {
		t.Fatal("release script left staged sidecar files behind")
	}
	check := exec.Command(bin, "check")
	check.Dir = t.TempDir()
	check.Env = []string{"PATH=" + check.Dir}
	digest, err := check.CombinedOutput()
	if err != nil || len(digest) != 64 || !strings.Contains(result, "lvx-auth linux/amd64 SHA-256: "+string(digest)) {
		t.Fatalf("standalone sidecar check failed: %v\n%s\n%s", err, digest, result)
	}
	run("", "git", "tag", "v1.2.4")
	run(tagError, "bash", script)
	if err := os.WriteFile(filepath.Join(root, "untracked"), nil, 0644); err != nil {
		t.Fatal(err)
	}
	run("untracked files", "bash", script)
}
