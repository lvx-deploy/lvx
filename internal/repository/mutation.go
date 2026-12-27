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
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"

	"lvx-deploy/internal/defaults"
)

var ErrProjectLocked = errors.New("project is busy")

type mutationKey struct{}
type mutationSession struct {
	repo     Repository
	paths    [2]string
	file     *os.File
	active   atomic.Bool
	once     sync.Once
	closeErr error
}

// BeginMutation acquires nonblocking, process-scoped ownership before a read
// that informs a write. Nested calls with this context borrow ownership; only
// the outer release closes it. Contention never waits across a user prompt.
func BeginMutation(ctx context.Context, repo Repository) (context.Context, func() error, error) {
	if err := ctx.Err(); err != nil {
		return ctx, nil, err
	}
	paths, err := projectPaths(repo)
	if err != nil {
		return ctx, nil, err
	}
	if current, ok := ctx.Value(mutationKey{}).(*mutationSession); ok {
		if !current.active.Load() {
			return ctx, nil, errors.New("project mutation session is closed")
		}
		if current.paths != paths {
			return ctx, nil, errors.New("nested mutation targets a different project")
		}
		return ctx, func() error { return nil }, nil
	}
	dir := filepath.Join(filepath.Dir(paths[0]), defaults.LocalConfigDir)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return ctx, nil, fmt.Errorf("create project lock directory: %w", err)
	}
	if err := syncDirectory(filepath.Dir(dir)); err != nil {
		return ctx, nil, fmt.Errorf("sync project lock directory entry: %w", err)
	}
	f, err := os.OpenFile(filepath.Join(filepath.Dir(paths[0]), defaults.MutationLockRelPath), os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return ctx, nil, fmt.Errorf("open project lock: %w", err)
	}
	if err := lockFile(f); err != nil {
		closeErr := f.Close()
		if errors.Is(err, ErrProjectLocked) {
			return ctx, nil, errors.Join(fmt.Errorf("%w: another LVX command is modifying %s; retry when it finishes", ErrProjectLocked, filepath.Dir(paths[0])), closeErr)
		}
		return ctx, nil, errors.Join(fmt.Errorf("acquire project lock: %w", err), closeErr)
	}
	if err := ctx.Err(); err != nil {
		_ = f.Close()
		return ctx, nil, err
	}
	session := &mutationSession{repo: repo, paths: paths, file: f}
	session.active.Store(true)
	if err := RecoverCheckpoint(repo); err != nil {
		return ctx, nil, errors.Join(err, session.release())
	}
	return context.WithValue(ctx, mutationKey{}, session), session.release, nil
}

// Leave the lock file in place, even after a local purge. Recreating the path
// could let two processes lock different inodes for the same project.
func (s *mutationSession) release() error {
	s.once.Do(func() { s.active.Store(false); s.closeErr = s.file.Close() })
	return s.closeErr
}

// FromContext returns the repository owned by the current mutation session, or
// a default repository for a standalone read. It does not acquire a lock.
func FromContext(ctx context.Context) Repository {
	if session, ok := ctx.Value(mutationKey{}).(*mutationSession); ok {
		return session.repo
	}
	return New()
}

func projectPaths(repo Repository) (paths [2]string, err error) {
	for i, path := range []string{repo.GetPlanPath(), repo.GetStatePath()} {
		abs, e := filepath.Abs(path)
		if e != nil {
			return paths, e
		}
		resolved, e := filepath.EvalSymlinks(abs)
		if errors.Is(e, os.ErrNotExist) {
			parent, parentErr := filepath.EvalSymlinks(filepath.Dir(abs))
			if parentErr != nil {
				return paths, parentErr
			}
			resolved, e = filepath.Join(parent, filepath.Base(abs)), nil
		}
		if e != nil {
			return paths, e
		}
		paths[i] = resolved
	}
	if filepath.Dir(paths[0]) != filepath.Dir(paths[1]) {
		return paths, errors.New("plan and state must share a project directory for mutation locking")
	}
	return paths, nil
}
