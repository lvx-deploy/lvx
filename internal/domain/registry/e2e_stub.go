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

package registry

import (
	"encoding/json"
	"fmt"

	"github.com/google/go-containerregistry/pkg/name"

	"lvx-deploy/internal/defaults"
)

const e2eStubDigest = "sha256:e2e0000000000000000000000000000000000000000000000000000000000001"

func e2eStubPinnedRef(imageRef string) (string, error) {
	ref, err := name.ParseReference(imageRef)
	if err != nil {
		return "", err
	}
	repo := ref.Context().String()
	repo = normalizeDockerHubDomain(imageRef, repo)
	return fmt.Sprintf("%s@%s", repo, e2eStubDigest), nil
}

func e2eStubTagAndSize(requestedTag string) TagAndSize {
	tag := requestedTag
	if tag == "" {
		tag = "latest"
	}
	return TagAndSize{Tag: normalizeTag(tag), FullSizeBytes: 1}
}

func e2eStubRegistryActive() bool {
	return defaults.E2EStubRegistryEnabled()
}

func recordE2EStubDockerHubTag(cap *WireCapture, imageRef, requestedTag string, ts TagAndSize) {
	if cap == nil {
		return
	}
	tagURL := DockerHubTagRequestURL(imageRef, requestedTag)
	if tagURL == "" {
		return
	}
	tagName := requestedTag
	if tagName == "" {
		tagName = "latest"
	}
	body, err := json.Marshal(map[string]any{
		"name":      normalizeTag(tagName),
		"full_size": ts.FullSizeBytes,
		"digest":    e2eStubDigest,
	})
	if err != nil {
		return
	}
	cap.Record("GET "+tagURL, body)
}

func e2eStubGitHubReleaseBody() []byte {
	body, _ := json.Marshal(map[string]any{
		"tag_name":     "v0.9.0",
		"draft":        false,
		"prerelease":   false,
		"name":         "v0.9.0",
		"published_at": "2026-01-01T00:00:00Z",
		"id":           1,
	})
	return body
}

func recordE2EStubGitHubRelease(cap *WireCapture, repoSlug string) {
	if cap == nil || repoSlug == "" {
		return
	}
	apiURL := GitHubLatestReleaseRequestURL(repoSlug)
	if apiURL == "" {
		return
	}
	cap.Record("GET "+apiURL, e2eStubGitHubReleaseBody())
}
