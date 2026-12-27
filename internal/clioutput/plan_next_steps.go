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

package clioutput

import "lvx-deploy/internal/clioutput/styles"

// FormatPlanNextSteps renders review + deploy command hints with a blank row between them.
func FormatPlanNextSteps(sty *styles.Styles) string {
	reg := DefaultMessageRegistry
	hints := []string{
		InfoLine(sty, reg.Get(InfoPlanReviewHint).Details),
		InfoLine(sty, reg.Get(InfoPlanDeployHint).Details),
	}
	return JoinPeerCommandHints(hints) + "\n\n"
}

// PresentPlanNextSteps prints the standard post-plan-edit review and deploy hints as one block.
func PresentPlanNextSteps(presenter Presenter) {
	sty := styles.New(styles.DetectEnabled())
	if sp, ok := presenter.(interface{ Styles() *styles.Styles }); ok {
		sty = sp.Styles()
	}
	_ = PresentBlock(presenter, FormatPlanNextSteps(sty))
}
