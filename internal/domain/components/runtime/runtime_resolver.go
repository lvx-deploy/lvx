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

package runtime

import (
	"fmt"
	"strings"
	"time"

	"lvx-deploy/internal/catalog"
	"lvx-deploy/internal/domain/registry"
	"lvx-deploy/internal/types/plan"
)

// splitRuntimeRef splits "vllm:v0.9.0" into ("vllm", "v0.9.0").
// If no tag is specified, tag is empty string.
func splitRuntimeRef(ref string) (runtimeID, tag string) {
	if i := strings.Index(ref, ":"); i >= 0 {
		return ref[:i], ref[i+1:]
	}
	return ref, ""
}

// ResolveFromRefDetail resolves a runtime ref to a digest-pinned snapshot and optional registry wire capture.
// It queries the catalog for the image template, then pins to a registry digest.
func ResolveFromRefDetail(ref string, captureWire bool) (plan.RuntimeResolution, ResolveTrace, error) {
	return resolveFromRefDetail(ref, captureWire, runtimeResolvers{
		latest:     registry.ResolveLatestGitHubReleaseTag,
		digest:     registry.ResolveDigest,
		tagAndSize: registry.ResolveTagAndSize,
	})
}

type runtimeResolvers struct {
	latest     func(string, *registry.WireCapture) (string, error)
	digest     func(string, *registry.WireCapture) (string, error)
	tagAndSize func(string, string, *registry.WireCapture) registry.TagAndSize
}

func resolveFromRefDetail(ref string, captureWire bool, resolvers runtimeResolvers) (plan.RuntimeResolution, ResolveTrace, error) {
	runtimeID, tag := splitRuntimeRef(ref)
	var cap *registry.WireCapture
	if captureWire {
		cap = registry.NewWireCapture()
	}
	var requestURLs []string
	var latestTag string
	if tag == "latest" {
		repo := catalog.RuntimeGitHubRepo(runtimeID)
		if repo == "" {
			return plan.RuntimeResolution{}, ResolveTrace{}, fmt.Errorf("runtime %q has no GitHub release repository", runtimeID)
		}
		requestURLs = append(requestURLs, "GET "+registry.GitHubLatestReleaseRequestURL(repo))
		var err error
		latestTag, err = resolvers.latest(repo, cap)
		if err != nil {
			return plan.RuntimeResolution{}, failedTrace(ref, "", requestURLs, cap), fmt.Errorf("resolving latest stable %s release: %w", runtimeID, err)
		}
		tag = latestTag
	}

	resolvedCatalogTag, err := catalog.ResolveRuntimeTag(runtimeID, tag)
	if err != nil {
		return plan.RuntimeResolution{}, ResolveTrace{}, fmt.Errorf("resolving runtime tag: %w", err)
	}
	taggedURI, err := catalog.ResolveRuntimeImage(runtimeID, resolvedCatalogTag)
	if err != nil {
		return plan.RuntimeResolution{}, ResolveTrace{}, fmt.Errorf("resolving runtime image: %w", err)
	}
	if manifestURL, ok := registry.ManifestHEADRequestURL(taggedURI); ok {
		requestURLs = append(requestURLs, "HEAD "+manifestURL)
	}
	digestPinnedURI, err := resolvers.digest(taggedURI, cap)
	if err != nil {
		return plan.RuntimeResolution{}, failedTrace(ref, taggedURI, requestURLs, cap), fmt.Errorf("resolving runtime image digest for %s (the container may not yet be published; retry or select another version): %w", resolvedCatalogTag, err)
	}
	if tagURL := registry.DockerHubTagRequestURL(taggedURI, resolvedCatalogTag); tagURL != "" {
		requestURLs = append(requestURLs, "GET "+tagURL)
	}
	ts := resolvers.tagAndSize(taggedURI, resolvedCatalogTag, cap)
	trace := ResolveTrace{
		CatalogRef: ref, CatalogTaggedURI: taggedURI, RegistryTag: ts.Tag,
		GitHubLatestTag: latestTag, RequestURLs: requestURLs,
	}
	if cap != nil {
		trace.WireExchanges = cap.Exchanges()
	}

	// Extract the sha256 digest from the pinned URI (e.g. "docker.io/vllm/vllm-openai@sha256:abc" → "sha256:abc")
	digest := ""
	if idx := strings.Index(digestPinnedURI, "@"); idx >= 0 {
		digest = digestPinnedURI[idx+1:]
	}

	return plan.RuntimeResolution{
		Runtime:          plan.RuntimeType(runtimeID),
		Tag:              resolvedCatalogTag,
		UpstreamImageRef: digestPinnedURI,
		Digest:           digest,
		FullSizeBytes:    ts.FullSizeBytes,
		ResolvedAt:       time.Now().UTC(),
	}, trace, nil
}

func failedTrace(ref, image string, urls []string, capture *registry.WireCapture) ResolveTrace {
	trace := ResolveTrace{CatalogRef: ref, CatalogTaggedURI: image, RequestURLs: urls}
	if capture != nil {
		trace.WireExchanges = capture.Exchanges()
	}
	return trace
}
