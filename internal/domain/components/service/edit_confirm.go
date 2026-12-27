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

package service

import (
	"strings"

	"lvx-deploy/internal/clioutput"
	"lvx-deploy/internal/types"
)

const editServiceInPlanConfirmQuestion = "Continue with updating this service in the plan?"

// EditConfirmPrompts returns confirmation prompts when instance type resolution
// picked a GPU far from the default g5.xlarge.
func (h *Handler) EditConfirmPrompts(_ *types.Project, _ types.Service, editOpts *ServiceEditOptions) []clioutput.ConfirmDialog {
	if editOpts == nil || !editOpts.InstanceTypeSet || strings.TrimSpace(editOpts.instanceJumpSection) == "" {
		return nil
	}
	return []clioutput.ConfirmDialog{{
		WarningSections: []string{editOpts.instanceJumpSection},
		Question:        editServiceInPlanConfirmQuestion,
		Strict:          true,
		StrictSkip:      editOpts.instanceJumpSkip,
	}}
}
