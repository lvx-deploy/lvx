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
	"fmt"

	"github.com/google/go-containerregistry/pkg/name"
)

// ManifestHEADRequestURL returns the OCI distribution manifest URL used for digest resolution (HEAD).
func ManifestHEADRequestURL(imageRef string) (string, bool) {
	ref, err := name.ParseReference(imageRef)
	if err != nil {
		return "", false
	}
	tag, ok := ref.(name.Tag)
	if !ok {
		return "", false
	}
	reg := tag.Context().RegistryStr()
	repo := tag.Context().RepositoryStr()
	return fmt.Sprintf("https://%s/v2/%s/manifests/%s", reg, repo, tag.TagStr()), true
}

// DockerHubTagRequestURL returns the Docker Hub per-tag metadata GET URL for verbose resolve output.
func DockerHubTagRequestURL(imageRef, requestedTag string) string {
	tag := requestedTag
	if tag == "" {
		tag = "latest"
	}
	tag = normalizeTag(tag)

	ref, err := name.ParseReference(imageRef)
	if err != nil {
		return ""
	}
	return dockerHubTagRequestURL(ref.Context().RepositoryStr(), tag)
}

func dockerHubTagRequestURL(repoPath, tagName string) string {
	return fmt.Sprintf("https://hub.docker.com/v2/repositories/%s/tags/%s/", repoPath, tagName)
}

// GitHubLatestReleaseRequestURL returns the GitHub releases API GET URL for verbose resolve output.
func GitHubLatestReleaseRequestURL(repoSlug string) string {
	if repoSlug == "" {
		return ""
	}
	return fmt.Sprintf("https://api.github.com/repos/%s/releases/latest", repoSlug)
}
