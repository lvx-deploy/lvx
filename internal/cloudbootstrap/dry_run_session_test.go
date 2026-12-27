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
	"testing"
)

func TestIsDryRunAWSSessionSkippable(t *testing.T) {
	t.Parallel()

	skippable := []error{
		ErrNotBootstrapped,
		fmt.Errorf("wrap: %w", ErrNotBootstrapped),
		ErrRootCredentials,
		ErrAutomationRoleAssume,
		fmt.Errorf("failed to validate AWS provider: %w", fmt.Errorf("AWS credentials validation failed: expired")),
		fmt.Errorf("no AWS credentials resolved: profile missing"),
		&AccountMismatchError{ProjectAccount: "111", CurrentAccount: "222"},
	}
	for i, err := range skippable {
		if !IsDryRunAWSSessionSkippable(err) {
			t.Errorf("case %d: expected skippable for %v", i, err)
		}
	}

	notSkippable := []error{
		nil,
		errors.New("failed to create AWS provider: invalid region"),
		errors.New("orchestrator is required"),
	}
	for i, err := range notSkippable {
		if IsDryRunAWSSessionSkippable(err) {
			t.Errorf("case %d: expected not skippable for %v", i, err)
		}
	}
}
