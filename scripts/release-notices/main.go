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

// Command release-notices collects license texts for both release targets from go list -deps.
package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
)

type dependency struct {
	Dir      string
	Standard bool
	Module   *struct {
		Main               bool
		Path, Version, Dir string
	}
}

// Include package-specific notices as well as the ones at the module root.
// Many AWS SDK modules ship identical licenses. Print each text once with all its sources.
func collect(input io.Reader, goRoot string) ([]byte, error) {
	seen := make(map[string]bool)
	texts := make(map[string][]string)
	decoder := json.NewDecoder(input)
	for {
		var pkg dependency
		if err := decoder.Decode(&pkg); err == io.EOF {
			break
		} else if err != nil {
			return nil, err
		}
		root, label := goRoot, "Go "+runtime.Version()
		if m := pkg.Module; m != nil {
			if m.Main {
				continue
			}
			root, label = m.Dir, m.Path+"@"+m.Version
		} else if !pkg.Standard {
			return nil, fmt.Errorf("unknown dependency in %s", pkg.Dir)
		}
		rel, err := filepath.Rel(root, pkg.Dir)
		if err != nil || root == "" || !filepath.IsLocal(rel) {
			return nil, fmt.Errorf("cannot locate dependency %s in %s", label, root)
		}
		for dir := pkg.Dir; !seen[dir]; dir = filepath.Dir(dir) {
			seen[dir] = true
			if err := readNotices(texts, dir, root, label, pkg.Standard); err != nil {
				return nil, err
			}
			if dir == root {
				break
			}
		}
	}
	if len(texts) == 0 {
		return nil, fmt.Errorf("no dependency notices found")
	}
	var sections []string
	for text, sources := range texts {
		slices.Sort(sources)
		sections = append(sections, strings.Join(sources, "\n")+"\n\n"+text)
	}
	slices.Sort(sections)
	return []byte(strings.Join(sections, "\n\n") + "\n"), nil
}

func readNotices(texts map[string][]string, dir, root, label string, standard bool) error {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	licensed := false
	for _, entry := range entries {
		if !entry.Type().IsRegular() {
			continue
		}
		name := entry.Name()
		switch strings.ToUpper(name) {
		case "LICENSE", "LICENSE.TXT", "LICENSE.MD", "LICENCE", "COPYING":
			licensed = true
		case "NOTICE", "NOTICE.TXT", "NOTICE.MD", "PATENTS":
		default:
			continue
		}
		path := filepath.Join(dir, name)
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		if err := addText(texts, path, label+" / "+filepath.ToSlash(rel)); err != nil {
			return err
		}
	}
	if dir != root || licensed {
		return nil
	}
	// Homebrew places the Go license one directory above libexec.
	if standard && filepath.Base(root) == "libexec" {
		return addText(texts, filepath.Join(root, "..", "LICENSE"), label+" / LICENSE")
	}
	return fmt.Errorf("missing license for %s", label)
}

func addText(texts map[string][]string, path, source string) error {
	text, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	if len(bytes.TrimSpace(text)) == 0 {
		return fmt.Errorf("empty notice in %s", source)
	}
	texts[string(text)] = append(texts[string(text)], source)
	return nil
}

func main() {
	if len(os.Args) != 2 {
		log.Fatal("usage: release-notices <lvx binary>")
	}
	text, err := collect(os.Stdin, runtime.GOROOT())
	if err != nil {
		log.Fatal(err)
	}
	binary, err := os.Open(os.Args[1])
	if err != nil {
		log.Fatal(err)
	}
	defer binary.Close()
	hash := sha256.New()
	if _, err := io.Copy(hash, binary); err != nil {
		log.Fatal(err)
	}
	if _, err := fmt.Fprintf(os.Stdout, "LVX Deploy third-party notices\nlvx SHA-256: %x\n\n%s", hash.Sum(nil), text); err != nil {
		log.Fatal(err)
	}
}
