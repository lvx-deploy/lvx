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
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
)

type temporaryFile interface {
	io.Writer
	Name() string
	Chmod(fs.FileMode) error
	Sync() error
	Close() error
}

type atomicFileOps struct {
	createTemp func(string, string) (temporaryFile, error)
	replace    func(string, string) error
	syncDir    func(string) error
}

var nativeFileOps = atomicFileOps{
	createTemp: func(dir, pattern string) (temporaryFile, error) { return os.CreateTemp(dir, pattern) },
	replace:    replaceFile,
	syncDir:    syncDirectory,
}

// writeAtomic installs a complete, synced file. Before replacement, failures
// leave the previous file intact. A directory-sync error is reported after the
// new file is installed: callers must not assume every error means no change.
func writeAtomic(path string, data []byte, ops atomicFileOps) (err error) {
	// Preserve existing file symlinks rather than replacing the link itself.
	if info, statErr := os.Lstat(path); statErr == nil && info.Mode()&os.ModeSymlink != 0 {
		path, err = filepath.EvalSymlinks(path)
		if err != nil {
			return fmt.Errorf("resolve destination symlink: %w", err)
		}
	} else if statErr != nil && !errors.Is(statErr, fs.ErrNotExist) {
		return statErr
	}
	var mode fs.FileMode = 0600
	if info, statErr := os.Stat(path); statErr == nil {
		if !info.Mode().IsRegular() {
			return fmt.Errorf("destination %s is not a regular file", path)
		}
		mode = info.Mode().Perm()
	} else if !errors.Is(statErr, fs.ErrNotExist) {
		return statErr
	}
	dir := filepath.Dir(path)
	f, err := ops.createTemp(dir, "."+filepath.Base(path)+"-*")
	if err != nil {
		return fmt.Errorf("create replacement: %w", err)
	}
	closed := false
	defer func() {
		if !closed {
			err = errors.Join(err, f.Close())
		}
		removeErr := os.Remove(f.Name())
		if removeErr != nil && !errors.Is(removeErr, fs.ErrNotExist) {
			err = errors.Join(err, fmt.Errorf("remove replacement: %w", removeErr))
		}
	}()
	if err = f.Chmod(mode); err != nil {
		return fmt.Errorf("set replacement permissions: %w", err)
	}
	n, err := f.Write(data)
	if err != nil {
		return fmt.Errorf("write replacement: %w", err)
	}
	if n != len(data) {
		return io.ErrShortWrite
	}
	if err = f.Sync(); err != nil {
		return fmt.Errorf("sync replacement: %w", err)
	}
	err = f.Close()
	closed = true
	if err != nil {
		return fmt.Errorf("close replacement: %w", err)
	}
	if err = ops.replace(f.Name(), path); err != nil {
		return fmt.Errorf("replace destination: %w", err)
	}
	if err = ops.syncDir(dir); err != nil {
		return fmt.Errorf("replacement installed but directory durability could not be confirmed: %w", err)
	}
	return nil
}
