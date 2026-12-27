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

//go:build !lvx_embedded_auth

package build

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

const Embedded = false

const mainRelPath = "cmd/lvx-auth"

// resolveModuleRoot returns the Go module root used to cross-compile lvx-auth.
func resolveModuleRoot() (string, error) {
	cmd := exec.Command("go", "env", "GOMOD")
	out, err := cmd.Output()
	if err != nil {
		return "", fmt.Errorf("go env GOMOD: %w", err)
	}
	modFile := strings.TrimSpace(string(out))
	if modFile == "" || modFile == "/dev/null" {
		wd, err := os.Getwd()
		if err != nil {
			return "", err
		}
		return wd, nil
	}
	return filepath.Dir(modFile), nil
}

// Verify checks the prerequisites for compiling from a development checkout.
func Verify(_ []string) error {
	if _, err := exec.LookPath("go"); err != nil {
		return fmt.Errorf("go is not installed or not on PATH")
	}
	root, err := resolveModuleRoot()
	if err != nil {
		return err
	}
	mainDir := filepath.Join(root, mainRelPath)
	if st, err := os.Stat(mainDir); err != nil || !st.IsDir() {
		return fmt.Errorf("lvx-auth source not found at %s", mainDir)
	}
	return nil
}

// Binary rebuilds the sidecar so local source changes take effect on the next image build.
func Binary(ctx context.Context, arch string) ([]byte, error) {
	modRoot, err := resolveModuleRoot()
	if err != nil {
		return nil, err
	}
	tmpDir, err := os.MkdirTemp("", "lvx-auth-build-*")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(tmpDir)

	outPath := filepath.Join(tmpDir, "lvx-auth")
	cmd := exec.CommandContext(ctx, "go", "build", "-trimpath", "-ldflags=-s -w", "-o", outPath, "./cmd/lvx-auth")
	cmd.Dir = modRoot
	cmd.Env = append(os.Environ(),
		"GOOS=linux",
		"GOARCH="+arch,
		"CGO_ENABLED=0",
	)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return nil, fmt.Errorf("cross-compile lvx-auth for linux/%s: %w (%s)", arch, err, strings.TrimSpace(stderr.String()))
	}

	return os.ReadFile(outPath)
}
