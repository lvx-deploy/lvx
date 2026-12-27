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
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/google/go-containerregistry/pkg/authn"
	"github.com/google/go-containerregistry/pkg/crane"
	"github.com/google/go-containerregistry/pkg/name"
)

const defaultResolveTimeout = 30 * time.Second

// ResolveDigest performs a lightweight registry manifest HEAD request for the
// given image reference (e.g. "docker.io/vllm/vllm-openai:latest") and returns
// a new reference pinned to the resolved digest
// (e.g. "docker.io/vllm/vllm-openai@sha256:abc123...").
//
// The tag-based ref is used as-is for the call; only the digest portion of the
// response is substituted. No image layers are downloaded.
func ResolveDigest(imageRef string, cap *WireCapture) (string, error) {
	if e2eStubRegistryActive() {
		pinned, err := e2eStubPinnedRef(imageRef)
		if err == nil {
			recordManifestHEADDigest(cap, imageRef, e2eStubDigest)
		}
		return pinned, err
	}

	ctx, cancel := context.WithTimeout(context.Background(), defaultResolveTimeout)
	defer cancel()

	opts := []crane.Option{
		crane.WithAuthFromKeychain(authn.DefaultKeychain),
		crane.WithContext(ctx),
	}

	digest, err := crane.Digest(imageRef, opts...)
	if err != nil {
		return "", fmt.Errorf("resolve digest for %q: %w", imageRef, err)
	}

	ref, err := name.ParseReference(imageRef)
	if err != nil {
		return "", fmt.Errorf("parse image reference %q: %w", imageRef, err)
	}

	repo := ref.Context().String()
	repo = normalizeDockerHubDomain(imageRef, repo)
	pinned := fmt.Sprintf("%s@%s", repo, digest)
	recordManifestHEADDigest(cap, imageRef, digest)
	return pinned, nil
}

func recordManifestHEADDigest(cap *WireCapture, imageRef, digest string) {
	if cap == nil {
		return
	}
	url, ok := ManifestHEADRequestURL(imageRef)
	if !ok {
		return
	}
	cap.Record("HEAD "+url, []byte("digest: "+digest+"\n"))
}

// normalizeDockerHubDomain replaces the canonical "index.docker.io" host with
// "docker.io" to match the image_template format in runtimes.yaml.
func normalizeDockerHubDomain(original, resolved string) string {
	if strings.HasPrefix(original, "docker.io/") {
		return strings.Replace(resolved, "index.docker.io/", "docker.io/", 1)
	}
	return resolved
}

// TagAndSize holds the resolved tag and full image size returned by ResolveTagAndSize.
type TagAndSize struct {
	Tag           string
	FullSizeBytes int64
}

// normalizeTag ensures a semver tag always has a leading "v" (e.g. "0.20.0" → "v0.20.0").
// Tags that are empty, "latest", already prefixed with "v", or non-semver are returned unchanged.
func normalizeTag(tag string) string {
	if tag == "" || tag == "latest" || strings.HasPrefix(tag, "v") {
		return tag
	}
	if len(tag) > 0 && tag[0] >= '0' && tag[0] <= '9' {
		return "v" + tag
	}
	return tag
}

// tagEntry is the shape of a single tag object returned by Docker Hub's per-tag API.
type tagEntry struct {
	Name     string `json:"name"`
	Digest   string `json:"digest"`
	FullSize int64  `json:"full_size"`
}

// fetchDockerHubTag fetches a single tag entry from Docker Hub using the
// per-tag endpoint: /v2/repositories/{repo}/tags/{tagName}/
// This avoids pagination and works for old tags not in the first page of listings.
func fetchDockerHubTag(ctx context.Context, repoPath, tagName string, cap *WireCapture) (*tagEntry, error) {
	apiURL := dockerHubTagRequestURL(repoPath, tagName)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, apiURL, nil)
	if err != nil {
		return nil, err
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}
	cap.Record("GET "+apiURL, body)

	var entry tagEntry
	if err := json.Unmarshal(body, &entry); err != nil {
		return nil, err
	}
	return &entry, nil
}

// ResolveTagAndSize fetches tag metadata from the Docker Hub per-tag endpoint:
//
//	GET /v2/repositories/{repo}/tags/{tagName}/
//
// This works for any tag ("latest", "v0.19.0", etc.) without pagination issues.
// The returned FullSizeBytes is the full_size field from the API response.
func ResolveTagAndSize(imageRef, requestedTag string, cap *WireCapture) TagAndSize {
	if e2eStubRegistryActive() {
		ts := e2eStubTagAndSize(requestedTag)
		recordE2EStubDockerHubTag(cap, imageRef, requestedTag, ts)
		return ts
	}

	tag := requestedTag
	if tag == "" {
		tag = "latest"
	}
	normalizedTag := normalizeTag(tag)

	ctx, cancel := context.WithTimeout(context.Background(), defaultResolveTimeout)
	defer cancel()

	ref, err := name.ParseReference(imageRef)
	if err != nil {
		return TagAndSize{Tag: normalizedTag}
	}
	repoPath := ref.Context().RepositoryStr()

	entry, err := fetchDockerHubTag(ctx, repoPath, normalizedTag, cap)
	if err != nil {
		return TagAndSize{Tag: normalizedTag}
	}
	return TagAndSize{Tag: normalizedTag, FullSizeBytes: entry.FullSize}
}

// githubReleaseResponse is the subset of the GitHub releases API response we need.
type githubReleaseResponse struct {
	TagName    string `json:"tag_name"`
	Draft      bool   `json:"draft"`
	Prerelease bool   `json:"prerelease"`
}

var stableReleaseTag = regexp.MustCompile(`^v?(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)$`)

// ResolveLatestGitHubReleaseTag returns the concrete stable tag designated latest
// by GitHub. Discovery failures are fatal; callers must not fall back silently.
func ResolveLatestGitHubReleaseTag(repoSlug string, cap *WireCapture) (string, error) {
	apiURL := GitHubLatestReleaseRequestURL(repoSlug)
	if apiURL == "" {
		return "", fmt.Errorf("GitHub repository is not configured")
	}
	if e2eStubRegistryActive() {
		recordE2EStubGitHubRelease(cap, repoSlug)
		return parseStableRelease(e2eStubGitHubReleaseBody())
	}
	return resolveLatestReleaseURL(apiURL, http.DefaultClient, cap)
}

func resolveLatestReleaseURL(apiURL string, client *http.Client, cap *WireCapture) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), defaultResolveTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, apiURL, nil)
	if err != nil {
		return "", fmt.Errorf("prepare latest release request: %w", err)
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	resp, err := client.Do(req)
	if err != nil {
		return "", fmt.Errorf("fetch latest GitHub release: %w", err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return "", fmt.Errorf("read latest GitHub release: %w", err)
	}
	cap.Record("GET "+apiURL, body)
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("fetch latest GitHub release: HTTP %d", resp.StatusCode)
	}
	return parseStableRelease(body)
}

func parseStableRelease(body []byte) (string, error) {
	var release githubReleaseResponse
	if err := json.Unmarshal(body, &release); err != nil {
		return "", fmt.Errorf("decode latest GitHub release: %w", err)
	}
	if release.Draft || release.Prerelease || !stableReleaseTag.MatchString(release.TagName) {
		return "", fmt.Errorf("latest GitHub release is not a stable semantic version")
	}
	return normalizeTag(release.TagName), nil
}
