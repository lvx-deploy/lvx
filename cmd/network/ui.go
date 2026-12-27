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

package network

import (
	"fmt"

	"lvx-deploy/internal/clioutput"
	"lvx-deploy/internal/command"
	networkpkg "lvx-deploy/internal/network"
	"lvx-deploy/internal/types/common"
	"lvx-deploy/internal/types/state"
)

func confirmEdgeDisable(presenter *clioutput.ConsolePresenter, yes bool, stateProj state.Project) (confirmed bool, showDeleteWarning bool) {
	showDeleteWarning = networkpkg.EdgeDeployed(stateProj)
	prompt := "Disable network edge?"
	if showDeleteWarning {
		prompt = "Delete network edge? The load balancer will be removed on the next deploy."
	}
	return command.ConfirmOrCancel(presenter, yes, prompt), showDeleteWarning
}

func confirmZoneCountExpand(
	presenter *clioutput.ConsolePresenter,
	yes bool,
	deployedCount, newCount int,
) bool {
	_ = presenter.Message(clioutput.DefaultMessageRegistry.Get(clioutput.WarnNetworkZoneCountExpand))
	prompt := fmt.Sprintf(
		"Increase foundation zone count from %d to %d?",
		deployedCount,
		newCount,
	)
	return command.ConfirmOrCancel(presenter, yes, prompt)
}

func finishNetworkPlanChange(presenter *clioutput.ConsolePresenter, successCode string, before, after any, successArgs ...any) {
	finishNetworkPlanChangeWithFollowUp(presenter, successCode, before, after, nil, successArgs...)
}

func finishNetworkPlanChangeWithFollowUp(presenter *clioutput.ConsolePresenter, successCode string, before, after any, afterDiff []clioutput.Message, successArgs ...any) {
	clioutput.PresentPlanMutationOutcome(presenter, clioutput.PlanMutationOutcome{
		Success:   clioutput.DefaultMessageRegistry.Get(successCode, successArgs...),
		Before:    before,
		After:     after,
		Messages:  afterDiff,
		NextSteps: true,
	})
}

func edgeDeleteWarningMessage(stateProj state.Project) clioutput.Message {
	if !networkpkg.EdgeDeployed(stateProj) {
		return clioutput.Message{}
	}
	return clioutput.DefaultMessageRegistry.Get(clioutput.WarnNetworkEdgeDelete)
}

func printNATModeChange(presenter *clioutput.ConsolePresenter, change networkpkg.NATModeChange, mode common.NATMode) {
	if change.AlreadySet {
		_ = presenter.Message(clioutput.DefaultMessageRegistry.Get(clioutput.InfoNetworkEdgeNATModeAlready, mode))
		return
	}
	if change.DeployedUpdate {
		_ = presenter.Message(clioutput.DefaultMessageRegistry.Get(clioutput.InfoNetworkEdgeEgressNATModeChanged))
	}
	if change.DisabledHint {
		_ = presenter.Message(clioutput.DefaultMessageRegistry.Get(clioutput.InfoNetworkEdgeEgressNATModeDisabledHint))
	}
	if change.SingleCrossAZ {
		_ = presenter.Message(clioutput.DefaultMessageRegistry.Get(clioutput.InfoNetworkEdgeEgressNATSingleCrossAZ))
	}
}
