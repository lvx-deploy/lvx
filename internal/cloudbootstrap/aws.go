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

package cloudbootstrap

import (
	"errors"
	"fmt"
	"strings"

	plantypes "lvx-deploy/internal/types/plan"
	"lvx-deploy/internal/types/state"
)

// Outcome describes the result of applying an AWS account binding.
type Outcome string

const (
	OutcomeNewlyBound      Outcome = "newly_bound"
	OutcomeAlreadyBound    Outcome = "already_bound"
	OutcomeRegionCorrected Outcome = "region_corrected"
)

var (
	// ErrRootCredentials indicates STS resolved the AWS account root user.
	ErrRootCredentials = errors.New("AWS root credentials are not allowed")
	// ErrAccountMismatch indicates credentials resolve to a different account than state.
	ErrAccountMismatch = errors.New("AWS account mismatch")
	// ErrProjectIDMismatch indicates plan and state project IDs differ.
	ErrProjectIDMismatch = errors.New("plan and state project IDs do not match")
)

// AWSIdentity is the durable cloud identity returned by STS GetCallerIdentity.
type AWSIdentity struct {
	AccountID string
	CallerARN string
}

// ApplyAWSBinding binds the project to identity.AccountID in state while keeping
// the plan-configured region authoritative. It is safe to call repeatedly.
func ApplyAWSBinding(plan plantypes.Project, stateProj state.Project, identity AWSIdentity) (state.Project, Outcome, bool, error) {
	if err := validateProjectIDs(plan, stateProj); err != nil {
		return stateProj, "", false, err
	}
	if IsRootCallerARN(identity.CallerARN) {
		return stateProj, "", false, ErrRootCredentials
	}

	planRegion := strings.TrimSpace(plan.Provider.AWS.Region)
	existingAccount := accountFromState(stateProj)
	if existingAccount != "" && existingAccount != identity.AccountID {
		return stateProj, "", false, fmt.Errorf(
			"%w: project is bootstrapped to account %s but credentials resolve to account %s",
			ErrAccountMismatch, existingAccount, identity.AccountID,
		)
	}

	beforeRegion := regionFromState(stateProj)
	out := ensureStateShell(plan, stateProj)
	if out.Provider.AWS == nil {
		out.Provider.AWS = &state.ProviderAWS{}
	}
	out.Provider.AWS.Region = planRegion
	out.Provider.AWS.AccountID = identity.AccountID

	changed := existingAccount == "" ||
		beforeRegion != planRegion ||
		stateProj.ID == ""

	var outcome Outcome
	switch {
	case existingAccount == "":
		outcome = OutcomeNewlyBound
	case beforeRegion != planRegion:
		outcome = OutcomeRegionCorrected
	default:
		outcome = OutcomeAlreadyBound
		changed = false
	}

	return out, outcome, changed, nil
}

// IsRootCallerARN reports whether the STS caller ARN is the AWS account root user.
func IsRootCallerARN(arn string) bool {
	arn = strings.TrimSpace(arn)
	return arn != "" && strings.HasSuffix(arn, ":root")
}

func validateProjectIDs(plan plantypes.Project, stateProj state.Project) error {
	if stateProj.ID == "" {
		return nil
	}
	if plan.ID != stateProj.ID {
		return fmt.Errorf("%w: plan has %q, state has %q", ErrProjectIDMismatch, plan.ID, stateProj.ID)
	}
	return nil
}

func ensureStateShell(plan plantypes.Project, stateProj state.Project) state.Project {
	if stateProj.ID != "" {
		return stateProj
	}
	out := state.Project{
		ID:   plan.ID,
		Name: plan.Name,
		Desc: plan.Desc,
		Meta: plan.Meta,
	}
	if plan.Provider.AWS != nil {
		out.Provider.AWS = &state.ProviderAWS{
			Region: strings.TrimSpace(plan.Provider.AWS.Region),
		}
	}
	return out
}

func accountFromState(stateProj state.Project) string {
	if stateProj.Provider.AWS == nil {
		return ""
	}
	return strings.TrimSpace(stateProj.Provider.AWS.AccountID)
}

func regionFromState(stateProj state.Project) string {
	if stateProj.Provider.AWS == nil {
		return ""
	}
	return strings.TrimSpace(stateProj.Provider.AWS.Region)
}
