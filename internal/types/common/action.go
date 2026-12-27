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

package common

type Action string

const (
	ActionCreate  Action = "CREATE"
	ActionUpdate  Action = "UPDATE"
	ActionRotate  Action = "ROTATE"
	ActionRepair  Action = "REPAIR"
	ActionStaging Action = "STAGING"
	ActionDelete  Action = "DELETE"
	ActionNoop    Action = "NOOP"
)

// HasOnDeploy reports whether a plan on_deploy value signals pending deploy work.
func HasOnDeploy(a Action) bool {
	return a != "" && a != ActionNoop
}

// Word returns the title-cased display verb for a Action.
func (a Action) Word() string {
	switch a {
	case ActionCreate:
		return "Create"
	case ActionUpdate:
		return "Update"
	case ActionRotate:
		return "Rotate"
	case ActionRepair:
		return "Repair"
	case ActionStaging:
		return "Staging"
	case ActionDelete:
		return "Delete"
	default:
		return string(a)
	}
}
