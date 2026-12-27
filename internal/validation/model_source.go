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

package validation

import (
	"fmt"
	"lvx-deploy/internal/types/common"
	"regexp"
	"strings"
)

// hfRepoRe matches a bare Hugging Face repo ID: <org>/<model>
// org and model names may contain alphanumerics, hyphens, underscores, and dots.
var hfRepoRe = regexp.MustCompile(`^[A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+$`)
var lvxModelIDRe = regexp.MustCompile(`^mdl-[a-z0-9]{8}$`)
var commitHashRe = regexp.MustCompile(`^[0-9a-fA-F]{40}$`)

// ParsedModelSource holds the result of parsing a --model flag value.
type ParsedModelSource struct {
	SourceType   common.ModelSourceType
	IsLvxModelID bool
	HFRepoID     string // e.g. "org/model" - set when SourceType == HF
	HFRevision   string // 40-char commit SHA, or non-SHA revision tag; empty means use default branch
}

// ModelSource validates the --model flag value and returns an error if the value
// is not a recognised model source format. Accepted formats:
//
//   - Hugging Face repo ID:             mistralai/Mistral-7B-Instruct-v0.2
//   - Hugging Face repo ID with commit:  mistralai/Mistral-7B-Instruct-v0.2:<40-hex-sha>
//   - LVX staged model artifact ID:    mdl-xxxxxxxx
func ModelSource(source string) error {
	_, err := ParseModelSource(source)
	return err
}

// ParseModelSource validates and classifies a model source.
// For LVX model artifact IDs (mdl-xxxxxxxx), SourceType is empty and
// IsLvxModelID is true because the upstream source type is state-derived.
func ParseModelSource(source string) (ParsedModelSource, error) {
	if source == "" {
		return ParsedModelSource{}, fmt.Errorf("model source must not be empty")
	}

	if isLvxModelID(source) {
		return ParsedModelSource{IsLvxModelID: true}, nil
	}

	// HF repo ID with revision: org/model:<revision>
	if idx := strings.LastIndex(source, ":"); idx != -1 {
		repoID := source[:idx]
		revision := source[idx+1:]
		if hfRepoRe.MatchString(repoID) {
			if revision == "" {
				return ParsedModelSource{}, fmt.Errorf(
					"invalid --model value %q: revision after ':' must not be empty",
					source,
				)
			}
			return ParsedModelSource{
				SourceType: common.ModelSourceTypeHuggingFace,
				HFRepoID:   repoID,
				HFRevision: revision,
			}, nil
		}
	}

	// Bare HF repo ID: org/model
	if hfRepoRe.MatchString(source) {
		return ParsedModelSource{
			SourceType: common.ModelSourceTypeHuggingFace,
			HFRepoID:   source,
		}, nil
	}

	return ParsedModelSource{}, fmt.Errorf(
		"invalid --model value %q: must be a HuggingFace model ID (org/model or org/model:<revision>) "+
			"or an LVX Deploy staged model ID (mdl-xxxxxxxx)",
		source,
	)
}

var hexRe = regexp.MustCompile(`^[0-9a-fA-F]+$`)

func isLvxModelID(source string) bool {
	return lvxModelIDRe.MatchString(source)
}

func isHexString(s string) bool {
	return hexRe.MatchString(s)
}

// HFModelRef validates a HuggingFace model reference for use as a model source.
// Accepted formats:
//   - "org/model"          - bare repo ID (resolves to default branch)
//   - "org/model:revision" - with revision; if the revision is all hex characters it must be ≥7 chars
//
// Returns an error if the source is empty, is an LVX model ID, or doesn't match HF format.
func HFModelRef(source string) error {
	_, _, err := ParseHFModelRef(source)
	return err
}

// ParseHFModelRef parses and validates a HuggingFace model reference.
// Returns the repoID (e.g. "org/model") and revision (may be empty if none was provided).
func ParseHFModelRef(source string) (repoID, revision string, err error) {
	if source == "" {
		return "", "", fmt.Errorf("model source must not be empty")
	}
	if isLvxModelID(source) {
		return "", "", fmt.Errorf(
			"invalid model source %q: must be a HuggingFace model ID (org/model or org/model:<revision>), not an LVX Deploy model ID",
			source,
		)
	}

	// Try with revision: org/model:rev
	if idx := strings.LastIndex(source, ":"); idx != -1 {
		rID := source[:idx]
		rev := source[idx+1:]
		if hfRepoRe.MatchString(rID) {
			if rev == "" {
				return "", "", fmt.Errorf(
					"invalid model source %q: revision after ':' must not be empty",
					source,
				)
			}
			// Hex-only revisions (commit SHAs) require at least 7 characters.
			if isHexString(rev) && len(rev) < 7 {
				return "", "", fmt.Errorf(
					"invalid model source %q: commit SHA prefix must be at least 7 characters (got %d)",
					source, len(rev),
				)
			}
			return rID, rev, nil
		}
	}

	// Bare HF repo ID: org/model
	if hfRepoRe.MatchString(source) {
		return source, "", nil
	}

	return "", "", fmt.Errorf(
		"invalid model source %q: must be a HuggingFace model ID (org/model or org/model:<revision>)",
		source,
	)
}

// ModelID validates that the given value is a valid LVX model ID (mdl-xxxxxxxx).
// Used by service --model flag validation to ensure the model references
// a model registered in the project's assets.
func ModelID(source string) error {
	if source == "" {
		return fmt.Errorf("model ID must not be empty")
	}
	if !isLvxModelID(source) {
		return fmt.Errorf("invalid --model value %q: must be an LVX Deploy model ID (mdl-xxxxxxxx)", source)
	}
	return nil
}

// ProjectModelRef validates that the given value is a valid reference to a model in the project's
// assets.models list - either a model ID (mdl-xxxxxxxx) or a valid model name.
// Actual existence in the project is checked by the adder/updater.
func ProjectModelRef(ref string) error {
	if ref == "" {
		return fmt.Errorf("model reference must not be empty")
	}
	if isLvxModelID(ref) {
		return nil
	}
	if IsCanonicalModelName(ref) {
		return nil
	}
	return fmt.Errorf(
		"invalid --model value %q: must be the name or ID of a model in the project's models list "+
			"(use `lvx model add` to add a model first)",
		ref,
	)
}
