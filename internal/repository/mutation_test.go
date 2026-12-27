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
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

func mutationTestRepo(dir string) *ProjectRepository {
	return NewWithPaths(filepath.Join(dir, "lvx-plan.yaml"), filepath.Join(dir, "lvx-state.yaml"))
}

func TestMutationOwnership(t *testing.T) {
	repo := mutationTestRepo(t.TempDir())
	ctx, release, err := BeginMutation(context.Background(), repo)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = release() })
	if FromContext(ctx) != repo {
		t.Fatal("owned repository was not reused")
	}
	if _, _, err := BeginMutation(context.Background(), repo); !errors.Is(err, ErrProjectLocked) {
		t.Fatalf("second owner=%v", err)
	}
	nested, borrowed, err := BeginMutation(ctx, repo)
	if err != nil {
		t.Fatal(err)
	}
	if FromContext(nested) != repo {
		t.Fatal("nested repository changed")
	}
	if err := borrowed(); err != nil {
		t.Fatal(err)
	}
	if _, _, err := BeginMutation(context.Background(), repo); !errors.Is(err, ErrProjectLocked) {
		t.Fatalf("borrower released owner: %v", err)
	}
	other := mutationTestRepo(t.TempDir())
	_, otherRelease, err := BeginMutation(context.Background(), other)
	if err != nil {
		t.Fatal(err)
	}
	if err := otherRelease(); err != nil {
		t.Fatal(err)
	}
	if _, _, err := BeginMutation(ctx, other); err == nil {
		t.Fatal("nested cross-project mutation accepted")
	}
	if err := repo.PurgeLocalProjectFiles(); err != nil {
		t.Fatal(err)
	}
	if _, _, err := BeginMutation(context.Background(), repo); !errors.Is(err, ErrProjectLocked) {
		t.Fatalf("purge changed lock identity: %v", err)
	}
	if err := release(); err != nil {
		t.Fatal(err)
	}
	if err := release(); err != nil {
		t.Fatal(err)
	}
	if _, _, err := BeginMutation(ctx, repo); err == nil {
		t.Fatal("closed context reused ownership")
	}
	_, again, err := BeginMutation(context.Background(), repo)
	if err != nil {
		t.Fatal(err)
	}
	if err := again(); err != nil {
		t.Fatal(err)
	}
	cancelled, cancel := context.WithCancel(context.Background())
	cancel()
	if _, _, err := BeginMutation(cancelled, repo); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled acquire=%v", err)
	}
}

func TestMutationDirectoryAlias(t *testing.T) {
	dir := t.TempDir()
	link := filepath.Join(t.TempDir(), "project")
	if err := os.Symlink(dir, link); err != nil {
		t.Skipf("directory symlinks unavailable: %v", err)
	}
	_, release, err := BeginMutation(context.Background(), mutationTestRepo(dir))
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	if _, _, err := BeginMutation(context.Background(), mutationTestRepo(link)); !errors.Is(err, ErrProjectLocked) {
		t.Fatalf("alias bypassed ownership: %v", err)
	}
}

func TestMutationLockChild(t *testing.T) {
	dir := os.Getenv("LVX_TEST_LOCK_DIR")
	if dir == "" {
		return
	}
	_, release, err := BeginMutation(context.Background(), mutationTestRepo(dir))
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	fmt.Println("LOCKED")
	_, _ = io.Copy(io.Discard, os.Stdin)
}

func TestMutationLockReleasedAfterProcessExit(t *testing.T) {
	dir := t.TempDir()
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	child := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestMutationLockChild$")
	child.Env = append(os.Environ(), "LVX_TEST_LOCK_DIR="+dir)
	stdout, err := child.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	stdin, err := child.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	defer stdin.Close()
	child.Stderr = os.Stderr
	if err := child.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = child.Process.Kill() })
	ready, err := bufio.NewReader(stdout).ReadString('\n')
	if err != nil || ready != "LOCKED\n" {
		t.Fatalf("child readiness=%q err=%v", ready, err)
	}
	repo := mutationTestRepo(dir)
	if _, _, err := BeginMutation(context.Background(), repo); !errors.Is(err, ErrProjectLocked) {
		t.Fatalf("cross-process contention=%v", err)
	}
	if err := child.Process.Kill(); err != nil {
		t.Fatal(err)
	}
	_ = child.Wait()
	// The persistent file remains, but the kernel releases ownership on exit.
	_, release, err := BeginMutation(context.Background(), repo)
	if err != nil {
		t.Fatal(err)
	}
	if err := release(); err != nil {
		t.Fatal(err)
	}
}
