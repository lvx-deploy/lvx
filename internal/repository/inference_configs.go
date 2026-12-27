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
	"io/fs"
	"os"
	"path/filepath"
	"time"

	"lvx-deploy/internal/defaults"
)

func inferenceConfigsPath(name string) (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, defaults.LocalConfigDir, name), nil
}

func ReadInferenceConfigs() ([]byte, error) {
	path, err := inferenceConfigsPath("inference-configs.yaml")
	if err != nil {
		return nil, err
	}
	return readCatalogFile(path)
}

func readCatalogFile(path string) ([]byte, error) {
	info, err := os.Lstat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("%s must be a regular file", filepath.Base(path))
	}
	return os.ReadFile(path)
}

// UpdateInferenceConfigs serializes independent projects' read-modify-write
// cycles. The lock stays on disk and is released by closing the descriptor.
func UpdateInferenceConfigs(update func([]byte) ([]byte, error)) error {
	path, err := inferenceConfigsPath("inference-configs.yaml")
	if err != nil {
		return err
	}
	return updateCatalogFile(path, update)
}

const communityFile = "community-v1.yaml"

// ReadCommunityCache never creates files or locks during inspection.
func ReadCommunityCache() ([]byte, time.Time, error) {
	path, err := inferenceConfigsPath(communityFile)
	if err != nil {
		return nil, time.Time{}, err
	}
	data, err := readCatalogFile(path)
	if err != nil || data == nil {
		return nil, time.Time{}, err
	}
	info, err := os.Stat(path)
	if err != nil {
		return nil, time.Time{}, err
	}
	return data, info.ModTime(), nil
}

// UpdateCommunityCache rechecks the last revision under lock before atomic replacement.
func UpdateCommunityCache(update func([]byte) ([]byte, error)) error {
	path, err := inferenceConfigsPath(communityFile)
	if err != nil {
		return err
	}
	return updateCatalogFile(path, update)
}

func updateCatalogFile(path string, update func([]byte) ([]byte, error)) error {
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return err
	}
	lock, err := os.OpenFile(path+".lock", os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return err
	}
	defer lock.Close()
	for i := 0; ; i++ {
		err = lockFile(lock)
		if !errors.Is(err, ErrProjectLocked) {
			break
		}
		if i >= 100 {
			return fmt.Errorf("local inference catalog is busy")
		}
		time.Sleep(10 * time.Millisecond)
	}
	if err != nil {
		return err
	}
	data, err := readCatalogFile(path)
	if err != nil {
		return err
	}
	next, err := update(data)
	if err != nil || next == nil {
		return err
	}
	if data != nil {
		if err = os.Chmod(path, 0600); err != nil {
			return err
		}
	}
	return writeAtomic(path, next, nativeFileOps)
}
