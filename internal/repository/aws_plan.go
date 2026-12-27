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

package repository

import (
	"errors"
	"fmt"
	"strings"

	"lvx-deploy/internal/awsregion"

	plantypes "lvx-deploy/internal/types/plan"
	"lvx-deploy/internal/types/state"
)

// ReadBothProjectsForAWS reads plan and state and validates that the project is
// initialized with an AWS provider configured in lvx-plan.yaml (or synthesized
// from state when the plan file is absent).
func ReadBothProjectsForAWS(repo Repository) (stateProj state.Project, plan plantypes.Project, err error) {
	stateProj, plan, err = repo.ReadBothProjects()
	if err != nil {
		return state.Project{}, plantypes.Project{}, wrapMissingProjectErr(err)
	}
	if err := ValidateAWSPlan(plan); err != nil {
		return state.Project{}, plantypes.Project{}, err
	}
	return stateProj, plan, nil
}

// ValidateAWSPlan ensures the merged plan has a project ID and a valid AWS region.
func ValidateAWSPlan(plan plantypes.Project) error {
	if strings.TrimSpace(plan.ID) == "" {
		return fmt.Errorf("project is not initialized; run `lvx project init`")
	}
	region := ""
	if plan.Provider.AWS != nil {
		region = strings.TrimSpace(plan.Provider.AWS.Region)
	}
	if region == "" {
		return fmt.Errorf("no AWS region configured in plan; run `lvx project init` or set provider.aws.region in lvx-plan.yaml")
	}
	return awsregion.Validate(region)
}

// AWSProfileFromPlan returns the AWS profile from the plan, if configured.
func AWSProfileFromPlan(plan plantypes.Project) string {
	if plan.Provider.AWS == nil {
		return ""
	}
	return strings.TrimSpace(plan.Provider.AWS.Profile)
}

// AWSOperatorRolesFromPlan returns operator IAM principal ARNs declared in the plan.
func AWSOperatorRolesFromPlan(plan plantypes.Project) []string {
	if plan.Provider.AWS == nil {
		return nil
	}
	return normalizeOperatorRoleARNs(plan.Provider.AWS.OperatorRoles)
}

func normalizeOperatorRoleARNs(many []string) []string {
	seen := make(map[string]struct{}, len(many)+1)
	out := make([]string, 0, len(many)+1)
	for _, role := range many {
		role = strings.TrimSpace(role)
		if role == "" {
			continue
		}
		if _, ok := seen[role]; ok {
			continue
		}
		seen[role] = struct{}{}
		out = append(out, role)
	}
	return out
}

// AWSRegionFromPlan returns the AWS region from the plan.
func AWSRegionFromPlan(plan plantypes.Project) string {
	if plan.Provider.AWS == nil {
		return ""
	}
	return strings.TrimSpace(plan.Provider.AWS.Region)
}

func wrapMissingProjectErr(err error) error {
	if errors.Is(err, ErrPlanNotFound) {
		return fmt.Errorf("%s: run `lvx project init` to initialize a project", err.Error())
	}
	return err
}
