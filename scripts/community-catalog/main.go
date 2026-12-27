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

// Command community-catalog prepares a signed YAML file for manual publication.
// It has no network or Git operations.
package main

import (
	"crypto/ed25519"
	"encoding/base64"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"lvx-deploy/internal/inferencefix"
)

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(args []string) error {
	if len(args) < 2 || !filepath.IsAbs(args[1]) {
		return errors.New("use keygen /absolute/private/key or sign /absolute/private/key /path/to/community-v1.yaml")
	}
	switch {
	case args[0] == "keygen" && len(args) == 2:
		public, key, err := ed25519.GenerateKey(nil)
		if err != nil {
			return err
		}
		if err = writeNew(args[1], key.Seed()); err != nil {
			return err
		}
		_, err = os.Stdout.WriteString("CommunityPublicKey = \"" + base64.StdEncoding.EncodeToString(public) + "\"\n")
		return err
	case args[0] == "sign" && len(args) == 3:
		info, err := os.Lstat(args[1])
		if err != nil {
			return err
		}
		if !info.Mode().IsRegular() || info.Mode().Perm()&0077 != 0 || info.Size() != ed25519.SeedSize {
			return errors.New("expected a private 32-byte key file with owner-only permissions")
		}
		seed, err := os.ReadFile(args[1])
		if err != nil {
			return err
		}
		if len(seed) != ed25519.SeedSize {
			return errors.New("invalid signing key")
		}
		data, err := inferencefix.SignCommunityCatalog(ed25519.NewKeyFromSeed(seed))
		if err != nil {
			return err
		}
		return writeNew(args[2], data)
	default:
		return errors.New("expected keygen <key> or sign <key> <output>")
	}
}

func writeNew(path string, data []byte) error {
	out, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	_, err = out.Write(data)
	return errors.Join(err, out.Close())
}
