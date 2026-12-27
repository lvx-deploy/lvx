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

package instance

import (
	"context"
	"fmt"
	"strings"

	"lvx-deploy/internal/flags"
	"lvx-deploy/internal/instancepolicy"
	"lvx-deploy/internal/types"
	plantypes "lvx-deploy/internal/types/plan"
)

// Choice is a resolved EC2 instance type with optional region-offering metadata.
type Choice struct {
	Type         string
	GPU          *plantypes.ImageGPU
	Architecture string
	Accelerator  string
	Jump         string
	JumpSkip     string

	Offerings instancepolicy.Snapshot
}

// NormalizeType lowercases and validates an EC2 instance type flag value.
func NormalizeType(flagName, value string) (string, error) {
	value = strings.ToLower(strings.TrimSpace(value))
	if !instanceTypePattern.MatchString(value) {
		return "", invalidInstanceTypeError(flagName, value)
	}
	return value, nil
}

func invalidInstanceTypeError(flagName, value string) error {
	return fmt.Errorf("invalid --%s %q", flagName, value)
}

// ResolveService resolves regional fleet hardware; inferencepolicy validates support separately.
func ResolveService(ctx context.Context, project *types.Project, explicit string) (Choice, error) {
	explicit = strings.TrimSpace(explicit)
	if explicit != "" {
		normalized, err := NormalizeType(flags.ServiceInstanceType, explicit)
		if err != nil {
			return Choice{}, err
		}
		explicit = normalized
	}
	return instanceChoiceFromOfferings(ctx, project, explicit, lookupRegionOfferings(ctx, project), finalizeChoice, true)
}

func ResolveImageOfferings(ctx context.Context, project *types.Project, explicit string, offerings instancepolicy.Offerings) (Choice, error) {
	normalized := ""
	var err error
	if strings.TrimSpace(explicit) != "" {
		normalized, err = NormalizeType(flags.ImageInstanceType, explicit)
		if err != nil {
			return Choice{}, err
		}
	}
	return instanceChoiceFromOfferings(ctx, project, normalized, offerings, finalizeChoice, false)
}
