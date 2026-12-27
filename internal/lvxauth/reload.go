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

package lvxauth

import (
	"context"
	"fmt"
	"os"
	"sync"
	"time"
)

// Reloader refreshes the allowlist from file or cloud sources.
// Failed reloads leave the previous allowlist in place.
type Reloader struct {
	store *AllowlistStore

	// File mode
	configPath string

	// Cloud mode
	cloud CloudLoadConfig
	s3    S3API
	sm    SecretsAPI

	mu           sync.Mutex
	lastFileMod  time.Time
	lastRevision int64
}

// NewFileReloader builds a reloader that re-reads a local JSON allowlist.
func NewFileReloader(store *AllowlistStore, configPath string) *Reloader {
	return &Reloader{store: store, configPath: configPath}
}

// NewCloudReloader builds a reloader that fetches S3 + Secrets Manager.
func NewCloudReloader(store *AllowlistStore, cfg CloudLoadConfig, s3Client S3API, secrets SecretsAPI) *Reloader {
	r := &Reloader{store: store, cloud: cfg, s3: s3Client, sm: secrets}
	if store != nil {
		r.lastRevision = store.Revision()
	}
	return r
}

// Reload fetches a fresh allowlist and swaps it into the store on success.
// If the revision (cloud) or mtime (file) is unchanged, Reload is a no-op.
func (r *Reloader) Reload(ctx context.Context) error {
	if r == nil || r.store == nil {
		return fmt.Errorf("reloader is not configured")
	}
	r.mu.Lock()
	defer r.mu.Unlock()

	if r.configPath != "" {
		return r.reloadFile()
	}
	return r.reloadCloud(ctx)
}

func (r *Reloader) reloadFile() error {
	info, err := os.Stat(r.configPath)
	if err != nil {
		return fmt.Errorf("stat auth config: %w", err)
	}
	mod := info.ModTime()
	if r.store.Load() != nil && !r.lastFileMod.IsZero() && !mod.After(r.lastFileMod) {
		return nil
	}
	al, err := LoadAllowlistFile(r.configPath)
	if err != nil {
		return err
	}
	r.store.Store(al)
	r.lastFileMod = mod
	r.lastRevision = al.Revision
	return nil
}

func (r *Reloader) reloadCloud(ctx context.Context) error {
	manifest, err := fetchServiceAuthManifest(ctx, r.cloud, r.s3)
	if err != nil {
		return err
	}
	// Skip Secrets Manager when revision is unchanged (poll hot path).
	loaded := r.store.Load()
	if r.lastRevision != 0 && manifest.Revision == r.lastRevision && loaded != nil && !loaded.Incomplete {
		return nil
	}
	al, err := allowlistFromManifest(ctx, manifest, r.sm)
	if err != nil {
		return err
	}
	r.store.Store(al)
	r.lastRevision = al.Revision
	return nil
}

// ForceReload reloads even when revision/mtime appears unchanged (used by SIGHUP).
func (r *Reloader) ForceReload(ctx context.Context) error {
	if r == nil || r.store == nil {
		return fmt.Errorf("reloader is not configured")
	}
	r.mu.Lock()
	defer r.mu.Unlock()

	if r.configPath != "" {
		al, err := LoadAllowlistFile(r.configPath)
		if err != nil {
			return err
		}
		info, _ := os.Stat(r.configPath)
		r.store.Store(al)
		if info != nil {
			r.lastFileMod = info.ModTime()
		}
		r.lastRevision = al.Revision
		return nil
	}

	al, err := LoadAllowlistCloud(ctx, r.cloud, r.s3, r.sm)
	if err != nil {
		return err
	}
	r.store.Store(al)
	r.lastRevision = al.Revision
	return nil
}
