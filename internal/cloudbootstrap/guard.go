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

	"lvx-deploy/internal/types/state"
)

var (
	// ErrNotBootstrapped indicates the project has no cloud binding in state.
	ErrNotBootstrapped = errors.New("project has not been bootstrapped")
)

// AccountMismatchError is returned when operator credentials target a different account.
type AccountMismatchError struct {
	ProjectAccount string
	CurrentAccount string
}

func (e *AccountMismatchError) Error() string {
	if e == nil {
		return "AWS account mismatch"
	}
	return fmt.Sprintf(
		"AWS account mismatch: project is bootstrapped to account %s but credentials resolve to account %s",
		e.ProjectAccount, e.CurrentAccount,
	)
}

// BootstrapBinding holds cloud bootstrap metadata from state.
type BootstrapBinding struct {
	AccountID                 string
	AutomationRoleARN         string
	OperatorRoleARNs          []string
	SessionRoleARN            string
	SessionInstanceProfileARN string
	BootstrapStackName        string
	TemplateVersion           string
}

// BootstrapBindingFromState extracts bootstrap fields from state.
func BootstrapBindingFromState(stateProj state.Project) BootstrapBinding {
	if stateProj.Provider.AWS == nil {
		return BootstrapBinding{}
	}
	p := stateProj.Provider.AWS
	operatorRoleARNs := NormalizeOperatorRoleARNs(p.OperatorRoleARNs)
	return BootstrapBinding{
		AccountID:                 strings.TrimSpace(p.AccountID),
		AutomationRoleARN:         strings.TrimSpace(p.AutomationRoleARN),
		OperatorRoleARNs:          operatorRoleARNs,
		SessionRoleARN:            strings.TrimSpace(p.SessionRoleARN),
		SessionInstanceProfileARN: strings.TrimSpace(p.SessionInstanceProfileARN),
		BootstrapStackName:        strings.TrimSpace(p.BootstrapStackName),
		TemplateVersion:           strings.TrimSpace(p.BootstrapTemplateVersion),
	}
}

// EnsureBootstrapped verifies the project has a complete cloud binding.
func EnsureBootstrapped(stateProj state.Project) (BootstrapBinding, error) {
	binding := BootstrapBindingFromState(stateProj)
	if binding.AccountID == "" {
		return BootstrapBinding{}, fmt.Errorf("%w: run `lvx project bootstrap` to bind this project to your cloud provider account", ErrNotBootstrapped)
	}
	if binding.AutomationRoleARN == "" {
		return BootstrapBinding{}, fmt.Errorf("%w: automation role is missing from state; run `lvx project bootstrap`", ErrNotBootstrapped)
	}
	return binding, nil
}

// BootstrapIsComplete reports whether all bootstrap metadata fields are present.
func BootstrapIsComplete(binding BootstrapBinding) bool {
	return binding.AccountID != "" &&
		binding.AutomationRoleARN != "" &&
		binding.SessionRoleARN != "" &&
		binding.SessionInstanceProfileARN != "" &&
		binding.BootstrapStackName != ""
}

// BootstrapTemplateIsCurrent reports whether state matches the embedded template version.
func BootstrapTemplateIsCurrent(binding BootstrapBinding) bool {
	if binding.TemplateVersion == "" {
		return false
	}
	return binding.TemplateVersion == BootstrapTemplateVersion
}

// VerifyOperatorAccount ensures operator credentials match the bootstrapped project account.
func VerifyOperatorAccount(binding BootstrapBinding, operatorAccountID string) error {
	operatorAccountID = strings.TrimSpace(operatorAccountID)
	if operatorAccountID == "" {
		return errors.New("could not resolve AWS account from credentials")
	}
	if binding.AccountID != operatorAccountID {
		return &AccountMismatchError{
			ProjectAccount: binding.AccountID,
			CurrentAccount: operatorAccountID,
		}
	}
	return nil
}

// IsAccountMismatch reports whether err is an account mismatch.
func IsAccountMismatch(err error) bool {
	var mismatch *AccountMismatchError
	return errors.As(err, &mismatch)
}
