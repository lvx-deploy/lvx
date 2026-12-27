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
	"maps"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"lvx-deploy/internal/catalog"
	"lvx-deploy/internal/types/common"
	"lvx-deploy/internal/types/plan"
)

var runtimeArgName = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9-]*(?:[.][a-zA-Z0-9_-]+)*$`)

// Only protect options that would change LVX Deploy's model, transport,
// authentication or text-only integration. The engine owns value semantics.
func checkRuntimeArg(name, value string) error {
	if !runtimeArgName.MatchString(name) {
		return fmt.Errorf("invalid runtime argument name: use a long option without leading dashes")
	}
	if !utf8.ValidString(value) || strings.IndexFunc(value, unicode.IsControl) >= 0 {
		return fmt.Errorf("runtime argument %q contains invalid text or control characters", name)
	}
	base, _, _ := strings.Cut(strings.ToLower(name), ".")
	switch base {
	case "model", "revision", "tokenizer", "tokenizer-revision", "served-model-name",
		"host", "port", "uds", "root-path", "api-key", "ssl-keyfile", "ssl-certfile", "ssl-ca-certs", "ssl-cert-reqs",
		"language-model-only", "no-language-model-only", "enable-mm-embeds", "disable-mm-embeds", "no-enable-mm-embeds", "no-disable-mm-embeds",
		"reasoning-parser", "config":
		return fmt.Errorf("runtime argument %q is managed by LVX Deploy and cannot be overridden", name)
	}
	return nil
}

// RuntimeArgEdits validates the entire request before modifying a plan. vLLM
// accepts underscores as aliases for dashes in long option names.
func RuntimeArgEdits(set, remove []string) (common.RuntimeArgs, []string, error) {
	args := common.RuntimeArgs{}
	seen := map[string]bool{}
	var removed []string
	for i, raw := range slices.Concat(set, remove) {
		name, value, hasValue := strings.Cut(raw, "=")
		base, suffix, nested := strings.Cut(name, ".")
		name = strings.ReplaceAll(base, "_", "-")
		if nested {
			name += "." + suffix
		}
		if err := checkRuntimeArg(name, value); err != nil {
			return nil, nil, err
		}
		if seen[name] {
			return nil, nil, fmt.Errorf("runtime argument %q specified more than once", name)
		}
		seen[name] = true
		if i >= len(set) {
			if hasValue {
				return nil, nil, fmt.Errorf("--remove-runtime-arg expects a name without a value")
			}
			removed = append(removed, name)
		} else {
			if hasValue && value == "" {
				return nil, nil, fmt.Errorf("--runtime-arg expects name=value or a standalone name")
			}
			args[name] = value
		}
	}
	return args, removed, nil
}

func Inference(settings plan.ImageInference) error {
	for name, value := range settings.RuntimeArgs {
		if err := checkRuntimeArg(name, value); err != nil {
			return err
		}
	}
	return nil
}

// ImageInference checks the frozen image snapshot at build and rollout boundaries.
func ImageInference(img plan.Image) error {
	if err := Inference(img.Inference); err != nil {
		return err
	}
	r := img.Resolved
	// Metadata readiness is checked separately.
	if r == nil {
		return nil
	}
	if !maps.Equal(r.Inference.RuntimeArgs, img.Inference.RuntimeArgs) {
		return fmt.Errorf("inconsistent inference settings")
	}
	rule := catalog.Inference(r.Model.Source, string(r.Runtime.Type), r.Runtime.Tag)
	if r.TextOnly != rule.TextOnly {
		return fmt.Errorf("inconsistent text-serving settings")
	}
	if r.ReasoningParser != rule.ReasoningParser {
		return fmt.Errorf("inconsistent reasoning settings")
	}
	return nil
}
