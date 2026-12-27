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
	"strings"

	"lvx-deploy/internal/planner"
	"lvx-deploy/internal/servicescaling"
	"lvx-deploy/internal/types"
	"lvx-deploy/internal/types/common"
	plantypes "lvx-deploy/internal/types/plan"
	"lvx-deploy/internal/types/state"
)

func StepDone(
	op planner.Operation,
	key string,
	diff *planner.DiffResult,
	journal *state.AWSDeployJournal,
) bool {
	if diff == nil || key == "" {
		return false
	}

	if op.Action == common.ActionDelete {
		if journal != nil && journal.Status == state.StatusSuccess && journal.Operation == state.OperationDelete {
			return true
		}
	}

	var observedNetwork *types.Network
	if diff.State != nil {
		observedNetwork = diff.State.Network
	}
	switch op.ComponentType {
	case common.ComponentKindNetwork:
		target, _ := op.Component.(*types.Network)
		if op.Action == common.ActionDelete {
			return networkDeleteStepDone(key, target, observedNetwork, journal)
		}
		return NetworkStepDone(key, target, observedNetwork)
	case common.ComponentKindService:
		svc := MergeService(diff.Plan, diff.State, op.ComponentID)
		if op.Action == common.ActionDelete {
			return serviceDeleteStepDone(key, svc, journal)
		}
		return serviceStepDone(key, svc, journal, diff.Plan)
	case common.ComponentKindEndpoint:
		ept := findEndpoint(diff.State, op.ComponentID)
		if op.Action == common.ActionDelete {
			return endpointDeleteStepDone(key, ept, journal)
		}
		return endpointStepDone(key, ept, journal)
	case common.ComponentKindKey:
		keyComp := findKey(diff.State, op.ComponentID)
		if op.Action == common.ActionDelete {
			return keyDeleteStepDone(key, keyComp, journal)
		}
		return keyStepDone(op.Action, key, keyComp, journal)
	case common.ComponentKindModel:
		if op.Action == common.ActionDelete {
			return assetDeleteStepDone(key, types.StepAWSModelDeleteStart, types.StepAWSModelDeleteComplete, journal)
		}
	case common.ComponentKindImage:
		if op.Action == common.ActionDelete {
			return assetDeleteStepDone(key, types.StepAWSImageDeleteStart, types.StepAWSImageDeleteComplete, journal)
		}
	default:
		return false
	}
	return false
}

func findService(project *types.Project, id string) *types.Service {
	if project == nil {
		return nil
	}
	for i := range project.Services {
		if project.Services[i].ID == id {
			return &project.Services[i]
		}
	}
	return nil
}

func findEndpoint(project *types.Project, id string) *types.Endpoint {
	if project == nil {
		return nil
	}
	for i := range project.Endpoints {
		if project.Endpoints[i].ID == id {
			return &project.Endpoints[i]
		}
	}
	return nil
}

func findKey(project *types.Project, id string) *types.Key {
	if project == nil {
		return nil
	}
	for i := range project.Keys {
		if project.Keys[i].ID == id {
			return &project.Keys[i]
		}
	}
	return nil
}

func MergeService(planProj, stateProj *types.Project, id string) *types.Service {
	stateSvc := findService(stateProj, id)
	planSvc := findService(planProj, id)
	if stateSvc == nil && planSvc == nil {
		return nil
	}
	if stateSvc == nil {
		return planSvc
	}
	if planSvc == nil {
		return stateSvc
	}
	merged := *stateSvc
	merged.Plan = planSvc.Plan
	merged.OnDeploy = planSvc.OnDeploy
	merged.Meta = planSvc.Meta
	return &merged
}

func serviceStepDone(key string, svc *types.Service, journal *state.AWSDeployJournal, project *types.Project) bool {
	if svc == nil {
		return false
	}
	res := journalResource(journal)
	switch key {
	case types.StepAWSServiceDeployStart, types.StepAWSServiceDeployComplete:
		return svc.State.Status == state.ServiceStatusActive
	case types.StepAWSServiceIAMCreate:
		return res(types.ResourceKeyServiceIAMRole).ARN != ""
	case types.StepAWSServiceLogsCreate:
		return res(types.ResourceKeyServiceLogGroup).ARN != "" || res(types.ResourceKeyServiceLogGroup).Name != ""
	case types.StepAWSServiceUsageLogsReconcile:
		// Done when usage logging is off (nothing to create) or the group is recorded.
		// Retention drift is only visible to the live deploy audit.
		return !plantypes.EffectiveServiceLogging(svc.Plan.Logging).Usage.IsEnabled() ||
			res(types.ResourceKeyServiceUsageLogGroup).Name != ""
	case types.StepAWSServiceSGCreate:
		return res(types.ResourceKeyServiceSG).ID != ""
	case types.StepAWSServiceTGCreate:
		return res(types.ResourceKeyServiceTG).ARN != ""
	case types.StepAWSServiceCreateLT:
		return res(types.ResourceKeyServiceLT).ID != "" || res(types.ResourceKeyServiceLT).ARN != ""
	case types.StepAWSServiceCreateASG:
		if res(types.ResourceKeyServiceASG).ARN == "" && res(types.ResourceKeyServiceASG).Name == "" {
			return false
		}
		asgPending, _ := servicescaling.ReconcilePending(svc.State.ReconciledScaling, svc.Plan.Scaling, false)
		return !asgPending
	case types.StepAWSServiceCreateASGScalingPolicy:
		n := servicescaling.Norm(svc.Plan.Scaling)
		if !n.Elastic {
			return res(types.ResourceKeyServiceASGScalingPolicy).Name != "" ||
				res(types.ResourceKeyServiceASG).Name != ""
		}
		_, policyPending := servicescaling.ReconcilePending(svc.State.ReconciledScaling, svc.Plan.Scaling, false)
		if policyPending {
			return false
		}
		return res(types.ResourceKeyServiceASGScalingPolicy).Name != "" || res(types.ResourceKeyServiceASG).Name != ""
	case types.StepAWSServiceBootstrapListenerRuleCreate:
		if res(types.ResourceKeyServiceBootstrapListenerRule).ARN != "" {
			return true
		}
		if svc.State.Status == state.ServiceStatusActive && serviceHasHTTPListenerRouting(project, svc.ID) {
			return true
		}
		return false
	case types.StepAWSServiceWaitInstance, types.StepAWSServiceWaitReady:
		return svc.State.Status == state.ServiceStatusActive
	default:
		return false
	}
}

func endpointStepDone(key string, endpoint *types.Endpoint, journal *state.AWSDeployJournal) bool {
	if endpoint == nil {
		return false
	}
	aws := endpoint.State.AWS
	res := journalResource(journal)
	customHostname := endpoint.Plan.Hostname != ""

	switch key {
	case types.StepAWSEndpointDeployStart, types.StepAWSEndpointDeployComplete:
		return endpoint.State.Status == state.EndpointStatusActive
	case types.StepAWSEndpointVerifyService:
		return endpoint.State.Status == state.EndpointStatusActive ||
			endpoint.State.Status == state.EndpointStatusWaiting
	case types.StepAWSEndpointListenerRuleCreate:
		if aws != nil && aws.ListenerRuleARN != "" {
			return true
		}
		return res(types.ResourceKeyEndpointListenerRule).ARN != ""
	case types.StepAWSEndpointListenerRuleRetarget:
		return res(types.ResourceKeyEndpointTargetGroup).ARN != "" ||
			(aws != nil && strings.TrimSpace(aws.TargetGroupARN) != "")
	case types.StepAWSEndpointURLRecord:
		return aws != nil && aws.URL != ""
	case types.StepAWSEndpointCertificateRequest, types.StepAWSEndpointCertificateWaitValidation:
		if !customHostname {
			return true
		}
		return aws != nil && aws.CertificateARN != ""
	case types.StepAWSEndpointListenerHTTPSEnsure:
		if !customHostname {
			return true
		}
		return aws != nil && aws.ListenerARN != ""
	case types.StepAWSEndpointDNSVerify:
		if !customHostname {
			return true
		}
		return endpoint.State.Status == state.EndpointStatusActive
	default:
		return false
	}
}

func keyStepDone(action common.Action, stepKey string, keyComp *types.Key, journal *state.AWSDeployJournal) bool {
	if keyComp == nil {
		return false
	}
	res := journalResource(journal)
	switch stepKey {
	case types.StepAWSKeyDeployStart, types.StepAWSKeyDeployComplete:
		return keyComp.State.Status == state.KeyStatusActive
	case types.StepAWSKeyVerifyEndpoint:
		if action == common.ActionRotate {
			return false
		}
		return keyComp.Plan.EndpointID != ""
	case types.StepAWSKeySecretEnsure:
		if action != common.ActionCreate {
			return false
		}
		if keyComp.State.AWS != nil && keyComp.State.AWS.SecretARN != "" {
			return true
		}
		return res(types.ResourceKeyKeySecret).ARN != ""
	case types.StepAWSKeySecretRotate:
		if action != common.ActionRotate {
			return false
		}
		if journal != nil && journal.Operation == state.OperationRotate {
			if step, ok := journal.Steps[stepKey]; ok {
				return step.Status == state.StatusSuccess || step.Status == state.StatusSkipped
			}
			if journal.Status == state.StatusSuccess {
				return true
			}
		}
		return false
	default:
		return false
	}
}

func journalResource(journal *state.AWSDeployJournal) func(string) state.AWSDeployResource {
	return func(key string) state.AWSDeployResource {
		if journal == nil || journal.Resources == nil {
			return state.AWSDeployResource{}
		}
		return journal.Resources[key]
	}
}

func deleteJournalResourceStripped(journal *state.AWSDeployJournal, resourceKey string) bool {
	if journal == nil || journal.Operation != state.OperationDelete || resourceKey == "" {
		return false
	}
	if journal.Resources == nil || len(journal.Resources) == 0 {
		return false
	}
	_, present := journal.Resources[resourceKey]
	return !present
}

func networkDeleteStepDone(key string, _ *types.Network, stateNetwork *types.Network, journal *state.AWSDeployJournal) bool {
	if stateNetwork == nil {
		return false
	}
	journalRes := func(k string) state.AWSDeployResource {
		if stateNetwork.State.AWSDeployJournal() != nil && stateNetwork.State.AWSDeployJournal().Resources != nil {
			return stateNetwork.State.AWSDeployJournal().Resources[k]
		}
		if journal != nil && journal.Resources != nil {
			return journal.Resources[k]
		}
		return state.AWSDeployResource{}
	}
	if journal == nil {
		journal = stateNetwork.State.AWSDeployJournal()
	}

	switch key {
	case types.StepAWSDeleteListenerHTTP:
		return deleteJournalResourceStripped(journal, types.ResourceKeyListenerHTTP) ||
			journalRes(types.ResourceKeyListenerHTTP).ARN == ""
	case types.StepAWSDeleteALB:
		return deleteJournalResourceStripped(journal, types.ResourceKeyALB) ||
			journalRes(types.ResourceKeyALB).ARN == ""
	case types.StepAWSDeleteTargetGroup:
		return deleteJournalResourceStripped(journal, types.ResourceKeyTargetGroup) ||
			journalRes(types.ResourceKeyTargetGroup).ARN == ""
	case types.StepAWSDeleteSecurityGroups:
		return deleteJournalResourceStripped(journal, types.ResourceKeySecGroupALB) &&
			deleteJournalResourceStripped(journal, types.ResourceKeySecGroupBase)
	case types.StepAWSDeleteVPC:
		return deleteJournalResourceStripped(journal, types.ResourceKeyVPC) ||
			(stateNetwork.State.AWS != nil && stateNetwork.State.AWS.Foundation.VPC.ID == "")
	default:
		return deleteStepResourceStrippedByKey(journal, key)
	}
}

func deleteStepResourceStrippedByKey(journal *state.AWSDeployJournal, stepKey string) bool {
	resourceKey := planDeleteStepResourceKey(stepKey)
	if resourceKey == "" {
		return false
	}
	return deleteJournalResourceStripped(journal, resourceKey)
}

func planDeleteStepResourceKey(stepKey string) string {
	switch stepKey {
	case types.StepAWSServiceDeleteASG:
		return types.ResourceKeyServiceASG
	case types.StepAWSServiceDeleteLT:
		return types.ResourceKeyServiceLT
	case types.StepAWSServiceBootstrapListenerRuleDelete:
		return types.ResourceKeyServiceBootstrapListenerRule
	case types.StepAWSServiceDeleteTG:
		return types.ResourceKeyServiceTG
	case types.StepAWSServiceDeleteSG:
		return types.ResourceKeyServiceSG
	case types.StepAWSServiceDeleteIAM:
		return types.ResourceKeyServiceIAMRole
	case types.StepAWSServiceLogsDelete:
		return types.ResourceKeyServiceLogGroup
	case types.StepAWSEndpointListenerRuleDelete:
		return types.ResourceKeyEndpointListenerRule
	case types.StepAWSEndpointCertificateRelease:
		return types.ResourceKeyEndpointCertificate
	case types.StepAWSKeySecretDelete:
		return types.ResourceKeyKeySecret
	default:
		return ""
	}
}

func serviceDeleteStepDone(key string, svc *types.Service, journal *state.AWSDeployJournal) bool {
	if svc == nil {
		return false
	}
	if journal == nil {
		journal = svc.State.DeployJournal
	}
	switch key {
	case types.StepAWSServiceDeleteStart, types.StepAWSServiceDeleteComplete:
		return journal != nil && journal.Status == state.StatusSuccess
	default:
		return deleteStepResourceStrippedByKey(journal, key)
	}
}

func endpointDeleteStepDone(key string, endpoint *types.Endpoint, journal *state.AWSDeployJournal) bool {
	if endpoint == nil {
		return false
	}
	if journal == nil && endpoint.State.AWS != nil {
		journal = endpoint.State.AWS.DeployJournal
	}
	switch key {
	case types.StepAWSEndpointDeleteStart, types.StepAWSEndpointDeleteComplete:
		return journal != nil && journal.Status == state.StatusSuccess
	default:
		return deleteStepResourceStrippedByKey(journal, key)
	}
}

func assetDeleteStepDone(key, startKey, completeKey string, journal *state.AWSDeployJournal) bool {
	switch key {
	case startKey, completeKey:
		return journal != nil && journal.Status == state.StatusSuccess
	default:
		if journal == nil {
			return false
		}
		step, ok := journal.Steps[key]
		if !ok {
			return false
		}
		return step.Status == state.StatusSuccess || step.Status == state.StatusSkipped
	}
}

func keyDeleteStepDone(key string, keyComp *types.Key, journal *state.AWSDeployJournal) bool {
	if keyComp == nil {
		return false
	}
	if journal == nil && keyComp.State.AWS != nil {
		journal = keyComp.State.AWS.DeployJournal
	}
	switch key {
	case types.StepAWSKeyDeleteStart, types.StepAWSKeyDeleteComplete:
		return journal != nil && journal.Status == state.StatusSuccess
	default:
		return deleteStepResourceStrippedByKey(journal, key)
	}
}
