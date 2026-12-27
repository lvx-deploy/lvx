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

// Watch upstream vLLM releases or draft a pinned campaign. Neither mode uses AWS.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"lvx-deploy/internal/catalog"

	"github.com/google/go-containerregistry/pkg/authn"
	"github.com/google/go-containerregistry/pkg/crane"
)

const campaignDir = "test/e2e/testdata/qualification/campaigns"

var (
	stableTag     = regexp.MustCompile(`^v(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)$`)
	digestPattern = regexp.MustCompile(`^sha256:[0-9a-f]{64}$`)
	recipient     = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9-]*(/[a-zA-Z0-9][a-zA-Z0-9_-]*)?$`)
)

func main() {
	log.SetFlags(0)
	base, ok := catalog.RuntimeDefaultTag("vllm")
	if !ok || version(base) == nil {
		log.Fatal("a stable vLLM default is required")
	}
	args := os.Args[1:]
	var err error
	switch {
	case slices.Equal(args, []string{"watch"}), slices.Equal(args, []string{"watch", "--publish"}):
		publish := len(args) == 2
		if publish && os.Getenv("GITHUB_ACTIONS") != "true" {
			log.Fatal("publish only from the repository workflow")
		}
		err = watch(base, os.Getenv("LVX_VLLM_MAINTAINER"), publish, api, resolveDigest)
	case len(args) == 2 && args[0] == "prepare":
		tag := "v" + strings.TrimPrefix(args[1], "v")
		err = prepare(campaignDir, base, tag, api, resolveDigest)
	default:
		log.Fatal("usage: go run ./scripts/qualify-vllm watch [--publish] | prepare VERSION")
	}
	if err != nil {
		log.Fatal(err)
	}
}

func version(tag string) []int {
	parts := stableTag.FindStringSubmatch(tag)
	if parts == nil {
		return nil
	}
	var numbers []int
	for _, part := range parts[1:] {
		n, err := strconv.Atoi(part)
		if err != nil {
			return nil
		}
		numbers = append(numbers, n)
	}
	return numbers
}

func api(args ...string) ([]byte, error) {
	cmd := exec.Command("gh", append([]string{"api", "--hostname", "github.com"}, args...)...)
	cmd.Stderr = os.Stderr
	return cmd.Output()
}

func resolveDigest(tag string) (string, error) {
	image, err := catalog.ResolveRuntimeImage("vllm", tag)
	if err != nil {
		return "", err
	}
	// Public image metadata only. Avoid desktop credential helpers in unattended runs.
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	digest, err := crane.Digest(image, crane.WithAuth(authn.Anonymous), crane.WithContext(ctx))
	if err != nil {
		return "", err
	}
	if !digestPattern.MatchString(digest) {
		return "", fmt.Errorf("invalid container digest for %s", tag)
	}
	return digest, nil
}

type githubAPI func(...string) ([]byte, error)
type digestLookup func(string) (string, error)

type release struct {
	Tag        string `json:"tag_name"`
	Draft      bool
	Prerelease bool
}

func candidates(base string, get githubAPI) ([]string, error) {
	data, err := get("repos/"+catalog.RuntimeGitHubRepo("vllm")+"/releases?per_page=100", "--paginate", "--slurp")
	if err != nil {
		return nil, err
	}
	var pages [][]release
	if err := json.Unmarshal(data, &pages); err != nil {
		return nil, err
	}
	var tags []string
	for _, page := range pages {
		for _, r := range page {
			if !r.Draft && !r.Prerelease && slices.Compare(version(r.Tag), version(base)) > 0 {
				tags = append(tags, r.Tag)
			}
		}
	}
	slices.SortFunc(tags, func(a, b string) int { return slices.Compare(version(a), version(b)) })
	return slices.Compact(tags), nil
}

func prepare(dir, base, tag string, get githubAPI, resolve digestLookup) error {
	if slices.Compare(version(tag), version(base)) <= 0 {
		return fmt.Errorf("choose a stable version newer than %s", base)
	}
	tags, err := candidates(base, get)
	if err != nil {
		return err
	}
	if !slices.Contains(tags, tag) {
		return fmt.Errorf("%s is not a published stable release", tag)
	}
	digest, err := resolve(tag)
	if err != nil {
		return err
	}
	path := func(v string) string { return filepath.Join(dir, "vllm-"+v[1:]+".json") }
	data, err := os.ReadFile(path(base))
	if err != nil {
		return err
	}
	var campaign map[string]json.RawMessage
	if err := json.Unmarshal(data, &campaign); err != nil {
		return err
	}
	if string(campaign["runtime_version"]) != strconv.Quote(base) || string(campaign["runtime_type"]) != `"vllm"` {
		return fmt.Errorf("campaign does not match the catalog default %s", base)
	}
	campaign["campaign_id"] = json.RawMessage(strconv.Quote("vllm-" + strings.ReplaceAll(tag[1:], ".", "-")))
	campaign["runtime_version"] = json.RawMessage(strconv.Quote(tag))
	campaign["runtime_digest"] = json.RawMessage(strconv.Quote(digest))
	data, err = json.MarshalIndent(campaign, "", "  ")
	if err != nil {
		return err
	}
	f, err := os.OpenFile(path(tag), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0644)
	if err != nil {
		return err
	}
	_, err = f.Write(append(data, '\n'))
	if err := errors.Join(err, f.Close()); err != nil {
		return err
	}
	fmt.Printf("Drafted %s at %s. Review inherited rows and dependency pins before qualification.\n", path(tag), digest)
	return nil
}
