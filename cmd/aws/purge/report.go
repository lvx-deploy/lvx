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
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

func createPurgeReport(projectID string) (*os.File, string, error) {
	return createPurgeReportWithHome(projectID, os.UserHomeDir)
}

func createPurgeReportWithHome(projectID string, homeDir func() (string, error)) (*os.File, string, error) {
	home, err := homeDir()
	if err != nil {
		return nil, "", fmt.Errorf("resolve home directory for purge report: %w", err)
	}
	if strings.TrimSpace(home) == "" {
		return nil, "", fmt.Errorf("resolve home directory for purge report: home directory is empty")
	}
	dir, err := filepath.Abs(filepath.Join(home, ".lvx-deploy", "purge"))
	if err != nil {
		return nil, "", fmt.Errorf("resolve purge report directory: %w", err)
	}
	if err := os.MkdirAll(dir, 0700); err != nil {
		return nil, "", fmt.Errorf("create purge report directory %s: %w", dir, err)
	}
	pattern := fmt.Sprintf("lvx-purge-%s-%s-*.jsonl", projectID, time.Now().UTC().Format("20060102T150405.000000000Z"))
	file, err := os.CreateTemp(dir, pattern)
	if err != nil {
		return nil, "", fmt.Errorf("create purge report in %s: %w", dir, err)
	}
	return file, file.Name(), nil
}
