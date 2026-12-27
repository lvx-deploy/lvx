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

package pullthrough

import (
	"fmt"
	"strings"

	"lvx-deploy/internal/defaults"
	"lvx-deploy/internal/types/plan"
)

// CachedImageURIFromResolution builds the ECR pull-through cache URI for a
// digest-pinned runtime snapshot on an image.
func CachedImageURIFromResolution(registryURI, projectID string, rt plan.ImageRuntimeSnapshot) (string, error) {
	if strings.TrimSpace(rt.Digest) == "" {
		return "", fmt.Errorf("runtime digest is required")
	}
	if strings.TrimSpace(rt.UpstreamImageRef) == "" {
		return "", fmt.Errorf("runtime upstream_image_ref is required")
	}
	if strings.TrimSpace(registryURI) == "" {
		return "", fmt.Errorf("ECR registry URI is required")
	}
	return CachedImageURIFromUpstream(registryURI, projectID, rt.UpstreamImageRef, "") + "@" + strings.TrimSpace(rt.Digest), nil
}

// CachedImageURIFromUpstream builds the ECR pull-through cache URI for an upstream Docker reference.
// The repository prefix is the pull-through cache rule prefix. ECR sends every segment after that prefix upstream.
func CachedImageURIFromUpstream(registryURI, projectID, upstreamImageRef, tag string) string {
	prefix := defaults.RuntimePullThroughCachePrefix(projectID)
	imagePath := normalizeUpstreamImagePath(upstreamImageRef)
	cachedImage := strings.TrimSuffix(registryURI, "/") + "/" + prefix + "/" + imagePath
	if tag != "" {
		cachedImage += ":" + tag
	}
	return cachedImage
}

// ECRRepositoryFromUpstream returns the repository path under the PTC prefix.
func ECRRepositoryFromUpstream(projectID, upstreamImageRef string) string {
	prefix := defaults.RuntimePullThroughCachePrefix(projectID)
	return prefix + "/" + normalizeUpstreamImagePath(upstreamImageRef)
}

func normalizeUpstreamImagePath(imageRef string) string {
	imagePath := strings.TrimSpace(imageRef)
	for _, host := range []string{"registry-1.docker.io/", "docker.io/"} {
		if strings.HasPrefix(imagePath, host) {
			imagePath = strings.TrimPrefix(imagePath, host)
			break
		}
	}
	if idx := strings.Index(imagePath, "@"); idx != -1 {
		imagePath = imagePath[:idx]
	}
	if idx := strings.LastIndex(imagePath, ":"); idx != -1 {
		imagePath = imagePath[:idx]
	}
	return imagePath
}
