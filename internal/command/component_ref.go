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

package command

import (
	"fmt"
	"strings"

	"lvx-deploy/internal/assets"
	"lvx-deploy/internal/types/plan"
)

// ResolveComponentRef finds a component by exact ID, exact name, unique ID prefix,
// or unique name prefix. Returns nil, nil when nothing matches.
func ResolveComponentRef[T any](
	components []T,
	ref string,
	idExtractor func(T) string,
	nameExtractor func(T) string,
	kindLabel string,
) (*T, error) {
	ref = strings.TrimSpace(ref)
	if ref == "" {
		return nil, nil
	}
	if kindLabel == "" {
		kindLabel = "component"
	}

	if found, _ := FindComponentByID(components, ref, idExtractor); found != nil {
		return found, nil
	}
	if found, _ := FindComponentByName(components, ref, nameExtractor); found != nil {
		return found, nil
	}

	if match, labels := collectUniquePrefixMatches(components, ref, idExtractor, nameExtractor, func(c T, ref string) bool {
		return idPrefixMatch(idExtractor(c), ref)
	}); labels != nil {
		return nil, fmt.Errorf("ambiguous %s reference %q: %s", kindLabel, ref, strings.Join(labels, ", "))
	} else if match != nil {
		return match, nil
	}

	if match, labels := collectUniquePrefixMatches(components, ref, idExtractor, nameExtractor, func(c T, ref string) bool {
		name := nameExtractor(c)
		return name != "" && strings.HasPrefix(name, ref)
	}); labels != nil {
		return nil, fmt.Errorf("ambiguous %s reference %q: %s", kindLabel, ref, strings.Join(labels, ", "))
	} else if match != nil {
		return match, nil
	}

	return nil, nil
}

// ResolveModelPlanRef finds a plan model by ID, name, unique ID/name prefix, exact
// stored HuggingFace ref, or unique stored ref prefix.
func ResolveModelPlanRef(models []plan.Model, ref string) (*plan.Model, error) {
	idFn := func(m plan.Model) string { return m.ID }
	nameFn := func(m plan.Model) string { return m.Name }

	found, err := ResolveComponentRef(models, ref, idFn, nameFn, "model")
	if err != nil || found != nil {
		return found, err
	}
	return resolveModelByStoredRef(models, ref)
}

func resolveModelByStoredRef(models []plan.Model, ref string) (*plan.Model, error) {
	ref = strings.TrimSpace(ref)
	if ref == "" {
		return nil, nil
	}

	idFn := func(m plan.Model) string { return m.ID }
	nameFn := func(m plan.Model) string { return m.Name }

	for i := range models {
		if strings.TrimSpace(models[i].Ref) == ref {
			return &models[i], nil
		}
	}

	if match, labels := collectUniquePrefixMatches(models, ref, idFn, nameFn, func(m plan.Model, ref string) bool {
		stored := strings.TrimSpace(m.Ref)
		return stored != "" && strings.HasPrefix(stored, ref)
	}); labels != nil {
		return nil, fmt.Errorf("ambiguous model reference %q: %s", ref, strings.Join(labels, ", "))
	} else if match != nil {
		return match, nil
	}

	return nil, nil
}

// ModelMatchedByStoredRef reports whether selector matched the model via its stored Ref field.
func ModelMatchedByStoredRef(m *plan.Model, selector string) bool {
	if m == nil {
		return false
	}
	selector = strings.TrimSpace(selector)
	stored := strings.TrimSpace(m.Ref)
	if stored == "" || selector == "" {
		return false
	}
	return stored == selector || strings.HasPrefix(stored, selector)
}

func idPrefixMatch(id, ref string) bool {
	if id == "" || ref == "" {
		return false
	}
	if strings.HasPrefix(id, ref) {
		return true
	}
	if strings.Contains(ref, "-") {
		return false
	}
	sep := strings.Index(id, "-")
	if sep < 0 || sep+1 >= len(id) {
		return false
	}
	return strings.HasPrefix(id[sep+1:], ref)
}

func collectUniquePrefixMatches[T any](
	components []T,
	ref string,
	idExtractor func(T) string,
	nameExtractor func(T) string,
	match func(T, string) bool,
) (*T, []string) {
	var indices []int
	for i := range components {
		if match(components[i], ref) {
			indices = append(indices, i)
		}
	}
	switch len(indices) {
	case 0:
		return nil, nil
	case 1:
		return &components[indices[0]], nil
	default:
		labels := make([]string, 0, len(indices))
		for _, i := range indices {
			c := components[i]
			labels = append(labels, assets.ComponentLabel(idExtractor(c), nameExtractor(c)))
		}
		return nil, labels
	}
}
