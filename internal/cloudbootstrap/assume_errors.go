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
)

// FormatAutomationRoleAssumeError adds operator-role guidance to deploy-role assumption failures.
func FormatAutomationRoleAssumeError(err error, operatorRoleARNs []string) error {
	if err == nil {
		return nil
	}
	operatorRoleARNs = NormalizeOperatorRoleARNs(operatorRoleARNs)
	msg := strings.TrimSpace(err.Error())
	if !errors.Is(err, ErrAutomationRoleAssume) {
		msg = fmt.Sprintf("%v", err)
		err = fmt.Errorf("%w: %s", ErrAutomationRoleAssume, msg)
	}
	if len(operatorRoleARNs) == 0 {
		return err
	}
	rolesDisplay := strings.Join(operatorRoleARNs, ", ")
	return fmt.Errorf(
		"%w\nYour AWS login must match one of the project operator roles: %s\nAsk your AWS admin for SSO access to one of those roles, or log in with the profile for your team's LVX Deploy operator permission set",
		err,
		rolesDisplay,
	)
}
