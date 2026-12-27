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
	"regexp"
	"strings"
)

const (
	nameMaxLen              = 60
	companionKeySuffixLen   = 4 // len("-key") for auto-planned API keys on endpoint add.
	nameMaxLenCompanionBase = nameMaxLen - companionKeySuffixLen
	nameMaxLenModelImage    = 80
	companionKeySuffix      = "-key"
)

var (
	nameFormatRegex = regexp.MustCompile(`^[a-z][a-z0-9_-]*[a-z0-9]$`)

	reservedNames = map[string]struct{}{
		"lvx":     {},
		"admin":   {},
		"default": {},
		"test":    {},
	}
)

type nameKind string

const (
	projectKind  nameKind = "project"
	modelKind    nameKind = "model"
	imageKind    nameKind = "image"
	serviceKind  nameKind = "service"
	endpointKind nameKind = "endpoint"
	keyKind      nameKind = "key"
)

type nameFormatRules struct {
	kind          nameKind
	minLen        int
	maxLen        int
	reservedNames map[string]struct{}
}

var (
	projectNameRules = nameFormatRules{
		kind:          projectKind,
		minLen:        3,
		maxLen:        nameMaxLen,
		reservedNames: reservedNames,
	}
	modelNameRules = nameFormatRules{
		kind:   modelKind,
		minLen: 3,
		maxLen: nameMaxLenModelImage,
	}
	imageNameRules = nameFormatRules{
		kind:   imageKind,
		minLen: 3,
		maxLen: nameMaxLenModelImage,
	}
	serviceNameRules = nameFormatRules{
		kind:          serviceKind,
		minLen:        3,
		maxLen:        nameMaxLenCompanionBase,
		reservedNames: reservedNames,
	}
	endpointNameRules = nameFormatRules{
		kind:   endpointKind,
		minLen: 3,
		maxLen: nameMaxLenCompanionBase,
	}
	keyNameRules = nameFormatRules{
		kind:   keyKind,
		minLen: 3,
		maxLen: nameMaxLen,
	}
)

// NormalizeComponentName trims surrounding space and lowercases ASCII letters for plan storage.
func NormalizeComponentName(name string) string {
	return strings.ToLower(strings.TrimSpace(name))
}

func validateNameFormat(name string, rules nameFormatRules) error {
	if name == "" {
		return fmt.Errorf("%s name is required", rules.kind)
	}

	l := len(name)
	if l < rules.minLen || l > rules.maxLen {
		return fmt.Errorf(
			"%s name must be between %d and %d characters",
			rules.kind,
			rules.minLen,
			rules.maxLen,
		)
	}

	if !nameFormatRegex.MatchString(name) {
		return fmt.Errorf(
			"%s name can only be lowercase letters, numbers, dashes, and underscores; must start with a letter and can't end with a dash or underscore",
			rules.kind,
		)
	}

	if _, isReservedName := rules.reservedNames[name]; isReservedName {
		return fmt.Errorf("%s name %q is not allowed", rules.kind, name)
	}

	return nil
}

func prepareComponentName(name string, rules nameFormatRules) (string, error) {
	normalized := NormalizeComponentName(name)
	if err := validateNameFormat(normalized, rules); err != nil {
		return "", err
	}
	return normalized, nil
}

// CompanionKeyName returns the default API key name planned for a service or endpoint name.
func CompanionKeyName(baseName string) string {
	return baseName + companionKeySuffix
}

// PrepareProjectName normalizes and validates a project name for plan storage.
func PrepareProjectName(name string) (string, error) {
	return prepareComponentName(name, projectNameRules)
}

// PrepareModelName normalizes and validates a model name for plan storage.
func PrepareModelName(name string) (string, error) {
	return prepareComponentName(name, modelNameRules)
}

// PrepareImageName normalizes and validates an image name for plan storage.
func PrepareImageName(name string) (string, error) {
	return prepareComponentName(name, imageNameRules)
}

// PrepareServiceName normalizes and validates a service name for plan storage.
func PrepareServiceName(name string) (string, error) {
	return prepareComponentName(name, serviceNameRules)
}

// PrepareEndpointName normalizes and validates an endpoint name for plan storage.
func PrepareEndpointName(name string) (string, error) {
	return prepareComponentName(name, endpointNameRules)
}

// PrepareKeyName normalizes and validates a key name for plan storage.
func PrepareKeyName(name string) (string, error) {
	return prepareComponentName(name, keyNameRules)
}

// ProjectNameFormat checks that the given string is a valid project name.
func ProjectNameFormat(name string) error {
	_, err := PrepareProjectName(name)
	return err
}

// ModelNameFormat checks that the given string is a valid model name.
func ModelNameFormat(name string) error {
	_, err := PrepareModelName(name)
	return err
}

// ImageNameFormat checks that the given string is a valid image name.
func ImageNameFormat(name string) error {
	_, err := PrepareImageName(name)
	return err
}

// ServiceNameFormat checks that the given string is a valid service name.
func ServiceNameFormat(name string) error {
	_, err := PrepareServiceName(name)
	return err
}

// EndpointNameFormat checks that the given string is a valid endpoint name.
func EndpointNameFormat(name string) error {
	_, err := PrepareEndpointName(name)
	return err
}

// KeyNameFormat checks that the given string is a valid key name.
func KeyNameFormat(name string) error {
	_, err := PrepareKeyName(name)
	return err
}

// DerivedCompanionKeyNameFormat validates an auto-derived {base}-key name.
func DerivedCompanionKeyNameFormat(baseName string) error {
	return KeyNameFormat(CompanionKeyName(NormalizeComponentName(baseName)))
}

// IsCanonicalModelName reports whether name is already normalized and matches model name rules.
// Selectors use this to distinguish Hugging Face refs and plan lookups from bare name syntax.
func IsCanonicalModelName(name string) bool {
	if name != NormalizeComponentName(name) {
		return false
	}
	return validateNameFormat(name, modelNameRules) == nil
}
