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

package main

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

const releases = `[[
 {"tag_name":"v0.35.0"},{"tag_name":"v0.34.0"},{"tag_name":"v0.9.0"},
 {"tag_name":"v0.36.0","prerelease":true},{"tag_name":"v0.37.0","draft":true},
 {"tag_name":"v0.40.0rc1"},{"tag_name":"v0.40.0\n@other"},{"tag_name":"v00.38.0"}
],[
 {"tag_name":"v0.35.0"},{"tag_name":"v0.34.1"},{"tag_name":"v0.100.0"}
]]`

var pin = "sha256:" + strings.Repeat("a", 64)

func TestWatch(t *testing.T) {
	for _, publish := range []bool{false, true} {
		var posts, lookups []string
		get := func(args ...string) ([]byte, error) {
			switch args[0] {
			case "repos/vllm-project/vllm/releases?per_page=100":
				return []byte(releases), nil
			case issues + "?state=all&creator=github-actions%5Bbot%5D&per_page=100":
				return []byte(`[[{"title":"Review vLLM v0.34.1 for LVX Deploy","state":"closed"}],
				[{"title":"Renamed","body":"<!-- lvx-vllm-release:v0.35.0 -->"},
				{"title":"Review vLLM v0.100.0 for LVX Deploy","pull_request":{}}]]`), nil
			case issues:
				posts = append(posts, strings.Join(args, " "))
				return nil, nil
			default:
				t.Fatalf("unexpected endpoint %v", args)
				return nil, nil
			}
		}
		err := watch("v0.34.0", "org/team", publish, get, func(tag string) (string, error) {
			lookups = append(lookups, tag)
			return pin, nil
		})
		if err != nil || !slices.Equal(lookups, []string{"v0.100.0"}) {
			t.Fatalf("lookups %v, err %v", lookups, err)
		}
		if !publish {
			if len(posts) != 0 {
				t.Fatal("preview posted an issue")
			}
			continue
		}
		if len(posts) != 1 {
			t.Fatalf("posts %v", posts)
		}
		for _, want := range []string{
			"--method POST", marker("v0.100.0"), "@org/team", pin, "v0.34.0", "/releases/tag/v0.100.0",
			"test/qualification/runbook.md", ".agents/skills/qualify-vllm/SKILL.md for vLLM 0.100.0",
			"Stop before AWS",
		} {
			if !strings.Contains(posts[0], want) {
				t.Errorf("missing %s in issue", want)
			}
		}
	}
}

func TestWatchFailsClosed(t *testing.T) {
	for _, who := range []string{"", "@user", "team\n@other", "org/one/two"} {
		if watch("v0.34.0", who, true, nil, nil) == nil {
			t.Fatalf("accepted %q", who)
		}
	}
	for _, failure := range []string{"releases", "issues", "registry", "post"} {
		t.Run(failure, func(t *testing.T) {
			posts := 0
			fail := errors.New("unavailable")
			get := func(args ...string) ([]byte, error) {
				if args[0] == issues {
					posts++
					return nil, fail
				}
				if strings.Contains(args[0], "/"+failure+"?") {
					return nil, fail
				}
				if strings.Contains(args[0], "/releases?") {
					return []byte(`[[{"tag_name":"v0.35.0"}]]`), nil
				}
				return []byte("[[]]"), nil
			}
			err := watch("v0.34.0", "user", true, get, func(string) (string, error) {
				if failure == "registry" {
					return "", fail
				}
				return pin, nil
			})
			if !errors.Is(err, fail) || (failure == "post") != (posts == 1) {
				t.Fatalf("posts %d, err %v", posts, err)
			}
		})
	}
}

func TestPrepare(t *testing.T) {
	dir := t.TempDir()
	base := filepath.Join(dir, "vllm-0.34.0.json")
	src := `{"runtime_type":"vllm","runtime_version":"v0.34.0","runtime_digest":"old","rows":[{"revision":"keep"}]}`
	if err := os.WriteFile(base, []byte(src), 0600); err != nil {
		t.Fatal(err)
	}
	get := func(...string) ([]byte, error) { return []byte(releases), nil }
	resolve := func(tag string) (string, error) {
		if tag != "v0.35.0" {
			t.Fatalf("unexpected lookup for %s", tag)
		}
		return pin, nil
	}
	for _, tag := range []string{"../v0.35.0", "v0.34.0", "v0.35.1", "v0.36.0", "latest"} {
		if prepare(dir, "v0.34.0", tag, get, resolve) == nil {
			t.Fatalf("accepted %q", tag)
		}
	}
	if err := prepare(dir, "v0.34.0", "v0.35.0", get, resolve); err != nil {
		t.Fatal(err)
	}
	if err := prepare(dir, "v0.34.0", "v0.35.0", get, resolve); !errors.Is(err, os.ErrExist) {
		t.Fatalf("overwrite: %v", err)
	}
	data, err := os.ReadFile(filepath.Join(dir, "vllm-0.35.0.json"))
	if err != nil {
		t.Fatal(err)
	}
	var draft struct {
		Version string `json:"runtime_version"`
		Digest  string `json:"runtime_digest"`
		ID      string `json:"campaign_id"`
		Rows    []struct{ Revision string }
	}
	if json.Unmarshal(data, &draft) != nil || draft.Version != "v0.35.0" || draft.Digest != pin || draft.ID != "vllm-0-35-0" || len(draft.Rows) != 1 || draft.Rows[0].Revision != "keep" {
		t.Fatalf("draft: %s", data)
	}
	if original, err := os.ReadFile(base); err != nil || string(original) != src {
		t.Fatal("changed the baseline")
	}
}
