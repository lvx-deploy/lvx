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

	"lvx-deploy/internal/command"
	"lvx-deploy/internal/flags"
	"lvx-deploy/internal/types/plan"
)

// ServiceModelSelector validates --model for image add/edit when the plan is not available.
// Accepts HuggingFace refs, LVX model IDs, or syntactically valid project model names.
func ServiceModelSelector(value string) error {
	return imageModelSelector(value, nil)
}

// ImageModelSelector validates the model positional/--model for image add/edit.
// When models is non-empty, also accepts ID, name, stored HuggingFace ref, or unique prefixes
// that match a model in the plan (same rules as ResolveModelPlanRef).
func ImageModelSelector(value string, models []plan.Model) error {
	return imageModelSelector(value, models)
}

func imageModelSelector(value string, models []plan.Model) error {
	if value == "" {
		return fmt.Errorf("--%s is required", flags.ServiceModel)
	}
	if _, err := ParseModelSource(value); err == nil {
		return nil
	}
	if IsCanonicalModelName(value) {
		return nil
	}
	if len(models) > 0 {
		found, err := command.ResolveModelPlanRef(models, value)
		if err != nil {
			return err
		}
		if found != nil {
			return nil
		}
	}
	return fmt.Errorf(
		"invalid --%s value %q: must be a HuggingFace model ref (org/model), an LVX Deploy model ID (mdl-xxxxxxxx), or a model in the project (ID, name, ref, or unique prefix)",
		flags.ServiceModel,
		value,
	)
}

// ServiceRuntimeSelector validates --runtime for image add/edit.
// Accepts catalog runtime IDs with optional semver (@ or : separator). Empty defaults to vllm at resolve time.
func ServiceRuntimeSelector(value string) error {
	if value == "" {
		return nil
	}
	catalogRef := NormalizeRuntimeCatalogRef(value)
	if err := RuntimeRef(catalogRef); err != nil {
		return fmt.Errorf("invalid --%s value %q: %s", flags.ServiceRuntime, value, err.Error())
	}
	return nil
}
