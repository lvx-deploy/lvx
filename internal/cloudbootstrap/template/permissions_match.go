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

package template

import "strings"

func actionMatchesPattern(pattern, action string) bool {
	if pattern == action {
		return true
	}
	if strings.HasSuffix(pattern, "*") {
		return strings.HasPrefix(action, strings.TrimSuffix(pattern, "*"))
	}
	return false
}

func statementsAllowAction(stmts []DeployPermissionStatement, policies []string, action string, skipResourceTagGated bool) bool {
	policyFilter := map[string]struct{}{}
	for _, p := range policies {
		policyFilter[p] = struct{}{}
	}
	for _, stmt := range stmts {
		if stmt.Effect != "Allow" {
			continue
		}
		if len(policyFilter) > 0 {
			if _, ok := policyFilter[stmt.Policy]; !ok {
				continue
			}
		}
		if skipResourceTagGated && stmt.ResourceTagGated {
			continue
		}
		for _, a := range stmt.Action {
			if actionMatchesPattern(a, action) {
				return true
			}
		}
	}
	return false
}

func automationEffectiveAllows(stmts []DeployPermissionStatement, action string) bool {
	if !statementsAllowAction(stmts, []string{"LvxDeployBoundaryPolicy"}, action, false) {
		return false
	}
	return statementsAllowAction(stmts, automationIdentityPolicies, action, false)
}

func automationEffectiveAllowsWithoutResourceTagGate(stmts []DeployPermissionStatement, action string) bool {
	if !statementsAllowAction(stmts, []string{"LvxDeployBoundaryPolicy"}, action, true) {
		return false
	}
	return statementsAllowAction(stmts, automationIdentityPolicies, action, true)
}
