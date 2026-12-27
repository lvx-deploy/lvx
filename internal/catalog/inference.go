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

package catalog

import (
	"bytes"
	_ "embed"
	"fmt"
	"io"
	"maps"
	"slices"
	"strings"
	"time"

	"gopkg.in/yaml.v3"

	"lvx-deploy/internal/types/common"
	"lvx-deploy/internal/types/plan"
)

//go:embed inference-configs.yaml
var inferenceYAML []byte

type InferenceTarget struct {
	RepoID       string           `yaml:"repo_id"`
	Revision     string           `yaml:"revision"`
	Runtime      plan.RuntimeType `yaml:"runtime"`
	Tag          string           `yaml:"version"`
	Digest       string           `yaml:"digest"`
	InstanceType string           `yaml:"instance_type"`
}

func BuildTarget(source common.ModelSource, r plan.ImageRuntimeSnapshot, instance string) InferenceTarget {
	return InferenceTarget{source.HFRepoID(), source.HFRevision(), r.Type, r.Tag, r.Digest, instance}
}

type InferenceConfig struct {
	InferenceTarget `yaml:",inline"`
	Failure         string              `yaml:"failure"`
	Inference       plan.ImageInference `yaml:"inference,omitempty"`
	Alternative     string              `yaml:"alternative_instance_type,omitempty"`
	RecordedAt      time.Time           `yaml:"recorded_at"`
	Automatic       bool                `yaml:"-"` // Only populated from reviewed Community metadata.
}

type ModelRule struct {
	ID            string   `yaml:"id"`
	Name          string   `yaml:"name"`
	Architecture  string   `yaml:"architecture"`
	ModelType     string   `yaml:"model_type"`
	TextModelType string   `yaml:"text_model_type"`
	PipelineTags  []string `yaml:"pipeline_tags"`
	Runtime       string   `yaml:"runtime"`
	Version       string   `yaml:"version"`
	Parser        string   `yaml:"reasoning_parser,omitempty"`
}

// ReviewedBuildFix adds maintainer attribution to the same exact target and
// single change used by local fixes. ModelRule links to serving policy only.
type ReviewedBuildFix struct {
	ID                 string `yaml:"id"`
	ModelRule          string `yaml:"model_rule,omitempty"`
	InferenceConfig    `yaml:",inline"`
	Reason             string `yaml:"reason"`
	ApplyAutomatically bool   `yaml:"automatic,omitempty"`
}

type inferenceCatalog struct {
	revision uint64
	rules    []ModelRule
	fixes    []ReviewedBuildFix
}

var builtIn = loadInferenceCatalog(inferenceYAML)

func ModelRules() []ModelRule {
	rules := slices.Clone(builtIn.rules)
	for i := range rules {
		rules[i].PipelineTags = slices.Clone(rules[i].PipelineTags)
	}
	return rules
}

// CommunityRevision is the oldest build-fix snapshot this CLI will accept.
func CommunityRevision() uint64 { return builtIn.revision }

func BuildFixes() []ReviewedBuildFix {
	out := slices.Clone(builtIn.fixes)
	for i := range out {
		out[i].Inference.RuntimeArgs = maps.Clone(out[i].Inference.RuntimeArgs)
		out[i].Automatic = out[i].ApplyAutomatically
	}
	return out
}

func loadInferenceCatalog(data []byte) inferenceCatalog {
	var cfg struct {
		Version    int                `yaml:"schema_version"`
		Revision   uint64             `yaml:"catalog_revision"`
		Rules      []ModelRule        `yaml:"model_rules"`
		BuildFixes []ReviewedBuildFix `yaml:"build_fixes"`
	}
	dec := yaml.NewDecoder(bytes.NewReader(data))
	dec.KnownFields(true)
	if err := dec.Decode(&cfg); err != nil {
		panic(fmt.Errorf("load inference catalog: %w", err))
	}
	if cfg.Version != 1 || cfg.Revision == 0 || len(cfg.Rules) == 0 || dec.Decode(new(any)) != io.EOF {
		panic("invalid inference catalog")
	}
	ids := map[string]bool{}
	seen := map[[6]string]bool{}
	for _, r := range cfg.Rules {
		if r.ID == "" || ids[r.ID] {
			panic("missing or duplicate model rule ID")
		}
		ids[r.ID] = true
		if r.Name == "" || r.Architecture == "" || r.ModelType == "" || r.TextModelType == "" || r.Runtime == "" || r.Version == "" || len(r.PipelineTags) == 0 {
			panic("incomplete inference catalog entry")
		}
		for _, tag := range r.PipelineTags {
			k := [6]string{r.Architecture, r.ModelType, r.TextModelType, r.Runtime, r.Version, tag}
			if seen[k] {
				panic("ambiguous inference catalog entry")
			}
			seen[k] = true
		}
	}
	if err := ValidateReviewedFixes(cfg.Rules, cfg.BuildFixes); err != nil {
		panic(err)
	}
	return inferenceCatalog{revision: cfg.Revision, rules: cfg.Rules, fixes: cfg.BuildFixes}
}

// ValidateReviewedFixes checks references against the binary's immutable serving rules.
func ValidateReviewedFixes(rules []ModelRule, fixes []ReviewedBuildFix) error {
	ids := map[string]bool{}
	for _, r := range rules {
		ids[r.ID] = true
	}
	for _, f := range fixes {
		if f.ID == "" || ids[f.ID] || f.Reason == "" || f.RecordedAt.IsZero() ||
			f.RepoID == "" || f.Revision == "" || f.Runtime == "" || f.Tag == "" || f.Digest == "" || f.InstanceType == "" {
			return fmt.Errorf("incomplete or duplicate build fix %q", f.ID)
		}
		ids[f.ID] = true
		if f.ModelRule != "" && !slices.ContainsFunc(rules, func(r ModelRule) bool {
			return r.ID == f.ModelRule && r.Runtime == string(f.Runtime) && r.Version == strings.TrimPrefix(f.Tag, "v")
		}) {
			return fmt.Errorf("no matching model rule %q for build fix %q", f.ModelRule, f.ID)
		}
	}
	return nil
}

type InferenceSettings struct {
	KnownMultimodal, TextOnly bool
	ReasoningParser           string
}

// Inference recognizes the architecture even when the release or task is
// unsupported, so missing pipeline metadata cannot bypass the media guard.
func Inference(source common.ModelSource, runtime, version string) InferenceSettings {
	hf := source.HuggingFace
	var out InferenceSettings
	if hf == nil || hf.Config == nil || len(hf.Config.Architectures) != 1 {
		return out
	}
	c := hf.Config
	for _, r := range builtIn.rules {
		if c.Architectures[0] != r.Architecture || c.ModelType != r.ModelType || c.TextModelType != r.TextModelType {
			continue
		}
		out.KnownMultimodal = true
		if !strings.EqualFold(strings.TrimSpace(runtime), r.Runtime) || strings.TrimPrefix(strings.TrimSpace(version), "v") != r.Version || !slices.Contains(r.PipelineTags, strings.TrimSpace(hf.PipelineTag)) {
			continue
		}
		out.TextOnly = true
		out.ReasoningParser = r.Parser
		break
	}
	return out
}
