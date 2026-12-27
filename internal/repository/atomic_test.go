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
	"bytes"
	"errors"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

type failingTemporaryFile struct {
	*os.File
	stage string
	cause error
}

func (f failingTemporaryFile) Chmod(mode os.FileMode) error {
	if f.stage == "chmod" {
		return f.cause
	}
	return f.File.Chmod(mode)
}
func (f failingTemporaryFile) Write(p []byte) (int, error) {
	if f.stage == "write" {
		_, _ = f.File.Write(p[:3])
		return 3, f.cause
	}
	if f.stage == "short" {
		return 0, nil
	}
	return f.File.Write(p)
}
func (f failingTemporaryFile) Sync() error {
	if f.stage == "sync" {
		return f.cause
	}
	return f.File.Sync()
}
func (f failingTemporaryFile) Close() error {
	err := f.File.Close()
	if f.stage == "close" {
		return f.cause
	}
	return err
}

func TestAtomicWriteFailuresKeepPreviousFile(t *testing.T) {
	for _, stage := range []string{"create", "chmod", "write", "short", "sync", "close", "replace", "directory-sync"} {
		t.Run(stage, func(t *testing.T) {
			dir := t.TempDir()
			path := filepath.Join(dir, "state.yaml")
			old := []byte("previous complete YAML\n")
			if err := os.WriteFile(path, old, 0600); err != nil {
				t.Fatal(err)
			}
			cause := errors.New("injected " + stage)
			ops := nativeFileOps
			ops.createTemp = func(dir, pattern string) (temporaryFile, error) {
				if stage == "create" {
					return nil, cause
				}
				f, err := os.CreateTemp(dir, pattern)
				if err != nil {
					return nil, err
				}
				return failingTemporaryFile{f, stage, cause}, nil
			}
			if stage == "replace" {
				ops.replace = func(string, string) error { return cause }
			}
			if stage == "directory-sync" {
				ops.syncDir = func(string) error { return cause }
			}
			err := writeAtomic(path, []byte("replacement complete YAML\n"), ops)
			expected := cause
			if stage == "short" {
				expected = io.ErrShortWrite
			}
			if !errors.Is(err, expected) {
				t.Fatalf("error=%v, want %v", err, expected)
			}
			got, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			want := old
			if stage == "directory-sync" {
				want = []byte("replacement complete YAML\n")
			}
			if !bytes.Equal(got, want) {
				t.Fatalf("destination=%q want %q", got, want)
			}
			entries, err := os.ReadDir(dir)
			if err != nil {
				t.Fatal(err)
			}
			if len(entries) != 1 {
				t.Fatalf("temporary replacement leaked: %v", entries)
			}
		})
	}
}

func TestAtomicWritePermissionsAndSymlinks(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "plan.yaml")
	if err := writeAtomic(path, []byte("first"), nativeFileOps); err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" {
		info, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		if info.Mode().Perm() != 0600 {
			t.Fatalf("new file permissions=%v", info.Mode())
		}
		if err := os.Chmod(path, 0640); err != nil {
			t.Fatal(err)
		}
	}
	if err := writeAtomic(path, []byte("second"), nativeFileOps); err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS == "windows" {
		return
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0640 {
		t.Fatalf("existing permissions changed: %v", info.Mode())
	}
	link := filepath.Join(dir, "link.yaml")
	if err := os.Symlink(path, link); err != nil {
		t.Fatal(err)
	}
	if err := writeAtomic(link, []byte("third"), nativeFileOps); err != nil {
		t.Fatal(err)
	}
	info, err = os.Lstat(link)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode()&os.ModeSymlink == 0 {
		t.Fatal("file symlink was replaced")
	}
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "third" {
		t.Fatalf("symlink target=%q", got)
	}
}

func TestAtomicWriteReadersSeeCompleteFiles(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state.yaml")
	a, b := bytes.Repeat([]byte("a"), 128*1024), bytes.Repeat([]byte("b"), 128*1024)
	if err := writeAtomic(path, a, nativeFileOps); err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	result := make(chan error, 1)
	go func() {
		for {
			select {
			case <-done:
				result <- nil
				return
			default:
			}
			data, err := os.ReadFile(path)
			if err != nil {
				result <- err
				return
			}
			if !bytes.Equal(data, a) && !bytes.Equal(data, b) {
				result <- errors.New("reader observed partial replacement")
				return
			}
		}
	}()
	for i := 0; i < 20; i++ {
		data := a
		if i%2 == 1 {
			data = b
		}
		if err := writeAtomic(path, data, nativeFileOps); err != nil {
			close(done)
			<-result
			t.Fatal(err)
		}
	}
	close(done)
	if err := <-result; err != nil {
		t.Fatal(err)
	}
}
