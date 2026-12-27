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

//go:build lvx_embedded_auth

// Package build supplies Linux lvx-auth binaries for image builds.
package build

import (
	"context"
	"crypto/sha256"
	_ "embed"
	"fmt"
)

const Embedded = true

// The release script stages this file and supplies its digest from the same checkout.
//
//go:embed bundle/lvx-auth-linux-amd64
var linuxAMD64 []byte

var linuxAMD64SHA256 string

// Verify checks the sidecar needed by each planned image without running it on the host.
func Verify(architectures []string) error {
	for _, arch := range architectures {
		if _, err := Binary(context.Background(), arch); err != nil {
			return err
		}
	}
	return nil
}

// Binary returns read-only sidecar data. A release never falls back to local source.
func Binary(ctx context.Context, arch string) ([]byte, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if arch != "amd64" {
		return nil, fmt.Errorf("this release does not include lvx-auth for linux/%s", arch)
	}
	if len(linuxAMD64) == 0 || fmt.Sprintf("%x", sha256.Sum256(linuxAMD64)) != linuxAMD64SHA256 {
		return nil, fmt.Errorf("embedded lvx-auth for linux/amd64 failed SHA-256 verification")
	}
	return linuxAMD64, nil
}
