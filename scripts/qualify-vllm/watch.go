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
	"fmt"
	"strings"

	"lvx-deploy/internal/catalog"
)

const issues = "repos/{owner}/{repo}/issues"

func marker(tag string) string { return "<!-- lvx-vllm-release:" + tag + " -->" }
func title(tag string) string  { return "Review vLLM " + tag + " for LVX Deploy" }

func watch(base, who string, publish bool, get githubAPI, resolve digestLookup) error {
	if !recipient.MatchString(who) {
		return errors.New("set LVX_VLLM_MAINTAINER to a GitHub login or org/team without @")
	}
	tags, err := candidates(base, get)
	if err != nil || len(tags) == 0 {
		return err
	}
	// Include closed decisions. A renamed issue retains its marker, and a
	// contributor cannot suppress a release by creating a lookalike issue.
	data, err := get(issues+"?state=all&creator=github-actions%5Bbot%5D&per_page=100", "--paginate", "--slurp")
	if err != nil {
		return err
	}
	var pages [][]struct {
		Title, Body string
		PR          *struct{} `json:"pull_request"`
	}
	if err := json.Unmarshal(data, &pages); err != nil {
		return err
	}
	seen := map[string]bool{}
	for _, page := range pages {
		for _, issue := range page {
			if issue.PR != nil {
				continue
			}
			for _, tag := range tags {
				if issue.Title == title(tag) || strings.Contains(issue.Body, marker(tag)) {
					seen[tag] = true
				}
			}
		}
	}
	var pending error
	for _, tag := range tags {
		if seen[tag] {
			continue
		}
		digest, err := resolve(tag)
		if err != nil {
			pending = errors.Join(pending, fmt.Errorf("%s image unavailable, retry on next check: %w", tag, err))
			continue
		}
		body := fmt.Sprintf(`%s
@%s please review [vLLM %s](https://github.com/%s/releases/tag/%s) against the recommended default **%s**.

Container digest at discovery: %s

Follow test/qualification/runbook.md manually or give a coding agent this prompt in the CLI checkout:

    Follow .agents/skills/qualify-vllm/SKILL.md for vLLM %s.
    Review compatibility, prepare the candidate, and run offline checks. Stop before AWS.

- [ ] Review compatibility and run offline checks.
- [ ] Decide whether to defer or authorize a bounded AWS campaign.
- [ ] Review applicable results, privacy checks and verified cleanup.
- [ ] Record the maintainer decision on promotion.

Keep credentials and raw evidence private. This issue grants no AWS or promotion approval.`, marker(tag), who, tag, catalog.RuntimeGitHubRepo("vllm"), tag, base, digest, tag[1:])
		if !publish {
			fmt.Printf("%s\n%s\n", title(tag), body)
			continue
		}
		if _, err := get(issues, "--method", "POST", "-f", "title="+title(tag), "-f", "body="+body, "--silent"); err != nil {
			return fmt.Errorf("create issue for %s: %w", tag, err)
		}
		fmt.Println("Created:", title(tag))
	}
	return pending
}
