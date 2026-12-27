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

package snapshot

import (
	"sort"
	"strings"

	"lvx-deploy/internal/planner"
	"lvx-deploy/internal/types"
	"lvx-deploy/internal/types/common"
	"lvx-deploy/internal/types/state"
)

func journalResumeDisplayOperation(j *state.AWSDeployJournal) state.Operation {
	if j == nil {
		return state.OperationCreate
	}
	if j.Operation == state.OperationDelete {
		return state.OperationDelete
	}
	if isNetworkEdgeDeleteResumeStep(j.CurrentStep) {
		return state.OperationDelete
	}
	for stepKey, step := range j.Steps {
		if step.Status == state.StatusFailed && isNetworkEdgeDeleteResumeStep(stepKey) {
			return state.OperationDelete
		}
	}
	if strings.Contains(j.Error, "aws.network.delete_") || strings.Contains(j.Error, "aws.edge.delete_") {
		return state.OperationDelete
	}
	return j.Operation
}

func isNetworkEdgeDeleteResumeStep(stepKey string) bool {
	if stepKey == "" {
		return false
	}
	for _, key := range types.AWSNetworkEdgeDeleteStepOrder {
		if key == stepKey {
			return true
		}
	}
	return false
}

// NetworkResources lists journal resources for resume output. During edge
// delete (not full network delete), only edge-tagged keys are shown - foundation VPC/subnets
// stay deployed and are not pending deletion.
func NetworkResources(j *state.AWSDeployJournal) []state.AWSDeployResource {
	if j == nil {
		return nil
	}
	if journalResumeDisplayOperation(j) == state.OperationDelete && isNetworkEdgeDeleteResumeStep(j.CurrentStep) {
		return presentResourcesMatching(j.Resources, isEdgeDeleteResourceKey)
	}
	return PresentResources(j.Resources)
}

func isEdgeDeleteResourceKey(key string) bool {
	switch {
	case key == types.ResourceKeyALB,
		key == types.ResourceKeyTargetGroup,
		key == types.ResourceKeyListenerHTTP,
		key == types.ResourceKeyListenerHTTPS,
		key == types.ResourceKeySecGroupALB,
		key == types.ResourceKeySecGroupBase:
		return true
	case strings.HasPrefix(key, types.ResourceKeyNATEIP+"."),
		strings.HasPrefix(key, types.ResourceKeyNATGateway+"."),
		strings.HasPrefix(key, types.ResourceKeyRouteTablePrivate+"."):
		return true
	default:
		return false
	}
}

func presentResourcesMatching(resources map[string]state.AWSDeployResource, match func(string) bool) []state.AWSDeployResource {
	if len(resources) == 0 {
		return nil
	}
	keys := make([]string, 0, len(resources))
	for k := range resources {
		if match(k) {
			keys = append(keys, k)
		}
	}
	sort.Strings(keys)
	var out []state.AWSDeployResource
	for _, k := range keys {
		r := resources[k]
		if r.Status == state.ResourceStatusPresent {
			out = append(out, r)
		}
	}
	return out
}

func journalResumeActionable(j *state.AWSDeployJournal) bool {
	if j == nil {
		return false
	}

	switch j.Status {
	case state.StatusFailed, state.StatusPartial:
		return true
	case state.StatusRunning:
		for _, step := range j.Steps {
			if step.Status == state.StatusFailed {
				return true
			}
		}
		if j.CurrentStep == "" {
			return true
		}
		step, ok := j.Steps[j.CurrentStep]
		if !ok {
			return true
		}
		switch step.Status {
		case state.StatusSuccess, state.StatusSkipped:
			return false
		default:
			return true
		}
	default:
		return false
	}
}

// stepName returns a human-friendly name for a step key, falling back to the
// raw key when no display name is registered.
func PresentResources(resources map[string]state.AWSDeployResource) []state.AWSDeployResource {
	if len(resources) == 0 {
		return nil
	}

	keys := make([]string, 0, len(resources))
	for k := range resources {
		keys = append(keys, k)
	}
	sort.Strings(keys)

	var out []state.AWSDeployResource
	for _, k := range keys {
		r := resources[k]
		if r.Status == state.ResourceStatusPresent {
			out = append(out, r)
		}
	}
	return out
}

// resourceIdentifier returns " (id)" or " (name)" when available, else "".

// JournalAssessment describes local persisted evidence, not live AWS readiness.
type JournalAssessment struct {
	Actionable bool
	Operation  state.Operation
	Resources  []state.AWSDeployResource
}

func AssessJournal(j *state.AWSDeployJournal) JournalAssessment {
	facts := JournalAssessment{Actionable: journalResumeActionable(j), Operation: journalResumeDisplayOperation(j)}
	if j != nil {
		facts.Resources = PresentResources(j.Resources)
	}
	return facts
}

type ImageAction string

const (
	NoImageAction ImageAction = ""
	RetryImage    ImageAction = "retry"
	WatchImage    ImageAction = "watch"
)

func ImageFollowUp(img state.Image) ImageAction {
	if img.Status == state.ImageStatusError {
		return RetryImage
	}
	if state.ImageBuildActive(img) {
		return WatchImage
	}
	return NoImageAction
}
func FoundationRepairNeeded(net *types.Network) bool {
	return net != nil && net.State.AWS != nil && net.State.AWS.Foundation.Readiness.PublicRouting == state.PublicRoutingDegraded
}

type EndpointAssessment struct {
	Waiting   bool
	WaitingOn state.EndpointWaitingOn
	Journal   JournalAssessment
}

func AssessEndpoint(ept types.Endpoint) EndpointAssessment {
	facts := EndpointAssessment{Waiting: ept.State.Status == state.EndpointStatusWaiting, WaitingOn: ept.State.WaitingOn}
	if facts.Waiting && facts.WaitingOn == "" {
		facts.WaitingOn = state.EndpointWaitingOnDNSValidation
	}
	if ept.State.AWS != nil {
		facts.Journal = AssessJournal(ept.State.AWS.DeployJournal)
	}
	return facts
}

type ImageAssessment struct {
	Action    ImageAction
	ShowBlock bool
}

func AssessImage(diff *planner.DiffResult, img state.Image) ImageAssessment {
	facts := ImageAssessment{Action: ImageFollowUp(img)}
	if diff != nil && diff.Plan != nil {
		for _, desired := range diff.Plan.Assets.Images {
			if desired.ID == img.ID && desired.OnDeploy == common.ActionDelete {
				return ImageAssessment{}
			}
		}
	}
	facts.ShowBlock = facts.Action != NoImageAction
	if facts.Action == RetryImage && diff != nil {
		for _, retry := range diff.Images.ToBuild {
			if retry.ID == img.ID {
				facts.ShowBlock = false
				break
			}
		}
	}
	return facts
}
func CommonImageAction(diff *planner.DiffResult) ImageAction {
	if diff == nil || diff.State == nil {
		return NoImageAction
	}
	var commonAction ImageAction
	for _, img := range diff.State.Assets.StateImages {
		action := AssessImage(diff, img).Action
		if action == NoImageAction {
			continue
		}
		if commonAction == NoImageAction {
			commonAction = action
		} else if commonAction != action {
			return NoImageAction
		}
	}
	return commonAction
}
