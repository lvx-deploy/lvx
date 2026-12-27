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

package model

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"lvx-deploy/internal/defaults"
	"lvx-deploy/internal/types/common"
	"lvx-deploy/internal/types/plan"
)

// resolveHFModelRef resolves a HuggingFace model reference to a concrete commit SHA
// and returns a populated PlanModelResolved.
//
// repoID must be in "org/model" format. revision may be a branch, tag, commit SHA,
// or "latest" (which maps to "main").
//
// The HUGGING_FACE_TOKEN environment variable is used for authentication when set.
func resolveHFModelRef(ctx context.Context, repoID, revision string) (plan.ModelResolution, error) {
	detail, err := resolveHFModel(ctx, repoID, revision)
	if err != nil {
		return plan.ModelResolution{}, err
	}
	return detail.Resolution, nil
}

func resolveHFModel(ctx context.Context, repoID, revision string) (RefResolveDetail, error) {
	if repoID == "" {
		return RefResolveDetail{}, fmt.Errorf("repoID must not be empty")
	}
	// "latest" and empty revision both map to the default branch on HuggingFace.
	if revision == "" || revision == "latest" {
		revision = "main"
	}

	requestURL := hfRevisionAPIURL(repoID, revision)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, requestURL, nil)
	if err != nil {
		return RefResolveDetail{}, fmt.Errorf("building HuggingFace API request: %w", err)
	}
	req.Header.Set("Accept", "application/json")

	if token := os.Getenv(plan.EnvVarHuggingFaceToken); token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return RefResolveDetail{}, fmt.Errorf("contacting HuggingFace API: %w", err)
	}
	defer resp.Body.Close()

	switch resp.StatusCode {
	case http.StatusOK:
		// ok - fall through
	case http.StatusUnauthorized:
		return RefResolveDetail{}, fmt.Errorf(
			"HuggingFace API returned 401 for %q - the model may be private; set "+plan.EnvVarHuggingFaceToken,
			repoID,
		)
	case http.StatusNotFound:
		return RefResolveDetail{}, fmt.Errorf(
			"HuggingFace model %q (revision %q) not found; check the model ID and that the revision exists",
			repoID, revision,
		)
	default:
		return RefResolveDetail{}, fmt.Errorf(
			"HuggingFace API returned status %d for model %q",
			resp.StatusCode, repoID,
		)
	}

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return RefResolveDetail{}, fmt.Errorf("reading HuggingFace API response: %w", err)
	}

	var result hfRevisionAPIPayload
	if err := json.Unmarshal(body, &result); err != nil {
		return RefResolveDetail{}, fmt.Errorf("decoding HuggingFace API response: %w", err)
	}
	if result.SHA == "" {
		return RefResolveDetail{}, fmt.Errorf(
			"HuggingFace API returned empty SHA for %q@%s",
			repoID, revision,
		)
	}

	source := huggingFaceSourceFromAPI(repoID, result.SHA, result)
	source.Config = fetchHFConfig(ctx, requestURL, repoID, result.SHA)
	return RefResolveDetail{
		Resolution: plan.ModelResolution{
			Source: common.ModelSource{
				Type:        common.ModelSourceTypeHuggingFace,
				HuggingFace: source,
			},
			ResolvedAt: time.Now().UTC(),
		},
		RawBody:    append([]byte(nil), body...),
		RequestURL: requestURL,
	}, nil
}

var hfRevisionAPIURL = func(repoID, revision string) string {
	base := strings.TrimRight(os.Getenv(defaults.HFRevisionAPIBaseEnv), "/")
	if base == "" {
		base = "https://huggingface.co"
	}
	return fmt.Sprintf("%s/api/models/%s/revision/%s", base, repoID, url.PathEscape(revision))
}

// splitHFRef splits "org/model" or "org/model:revision" into its components.
// Returns ("", "") if the ref does not look like a HuggingFace model ID.
func splitHFRef(ref string) (repoID, revision string) {
	if idx := strings.LastIndex(ref, ":"); idx != -1 {
		candidate := ref[:idx]
		if strings.Count(candidate, "/") == 1 && candidate != "/" {
			return candidate, ref[idx+1:]
		}
	}
	if strings.Count(ref, "/") == 1 {
		return ref, ""
	}
	return "", ""
}
