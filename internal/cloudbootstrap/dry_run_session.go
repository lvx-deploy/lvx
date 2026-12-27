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
	"strings"
)

// IsDryRunAWSSessionSkippable reports whether deploy --dry-run may continue with a
// plan/state-only preview when opening the AWS deploy session failed.
func IsDryRunAWSSessionSkippable(err error) bool {
	if err == nil {
		return false
	}
	if IsCredentialResolutionError(err) {
		return true
	}
	for e := err; e != nil; e = errors.Unwrap(e) {
		switch {
		case errors.Is(e, ErrNotBootstrapped),
			errors.Is(e, ErrRootCredentials),
			errors.Is(e, ErrAutomationRoleAssume):
			return true
		case IsAccountMismatch(e):
			return true
		}
		if isAWSCredentialsValidationError(e) {
			return true
		}
	}
	return false
}

func isAWSCredentialsValidationError(err error) bool {
	if err == nil {
		return false
	}
	return strings.Contains(strings.ToLower(err.Error()), "aws credentials validation failed")
}
