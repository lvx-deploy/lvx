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

package deploy

import (
	"strings"

	"lvx-deploy/internal/types"
	"lvx-deploy/internal/types/state"
)

func deleteStepStripsJournalResources(status state.Status) bool {
	return status == state.StatusSuccess || status == state.StatusSkipped
}

func stripIndexedJournalResourceKeys(resources map[string]state.AWSDeployResource, prefix string) {
	if resources == nil || prefix == "" {
		return
	}
	prefixDot := prefix + "."
	for key := range resources {
		if key == prefix || strings.HasPrefix(key, prefixDot) {
			delete(resources, key)
		}
	}
}

func stripServiceJournalResourcesForDeleteStep(journal *state.AWSDeployJournal, stepKey string) {
	if journal == nil {
		return
	}
	if journal.Resources == nil {
		journal.Resources = map[string]state.AWSDeployResource{}
	}
	switch stepKey {
	case types.StepAWSServiceDeleteASG:
		delete(journal.Resources, types.ResourceKeyServiceASG)
	case types.StepAWSServiceDeleteLT:
		delete(journal.Resources, types.ResourceKeyServiceLT)
	case types.StepAWSServiceBootstrapListenerRuleDelete:
		delete(journal.Resources, types.ResourceKeyServiceBootstrapListenerRule)
	case types.StepAWSServiceDeleteTG:
		delete(journal.Resources, types.ResourceKeyServiceTG)
	case types.StepAWSServiceDeleteSG:
		delete(journal.Resources, types.ResourceKeyServiceSG)
	case types.StepAWSServiceDeleteIAM:
		delete(journal.Resources, types.ResourceKeyServiceIAMRole)
	case types.StepAWSServiceLogsDelete:
		delete(journal.Resources, types.ResourceKeyServiceLogGroup)
		delete(journal.Resources, types.ResourceKeyServiceUsageLogGroup)
	}
}

func stripEndpointJournalResourcesForDeleteStep(journal *state.AWSDeployJournal, stepKey string) {
	if journal == nil {
		return
	}
	if journal.Resources == nil {
		journal.Resources = map[string]state.AWSDeployResource{}
	}
	switch stepKey {
	case types.StepAWSEndpointListenerRuleDelete:
		delete(journal.Resources, types.ResourceKeyEndpointListenerRule)
	case types.StepAWSEndpointCertificateRelease:
		delete(journal.Resources, types.ResourceKeyEndpointCertificate)
	}
}

func stripKeyJournalResourcesForDeleteStep(journal *state.AWSDeployJournal, stepKey string) {
	if journal == nil {
		return
	}
	if journal.Resources == nil {
		journal.Resources = map[string]state.AWSDeployResource{}
	}
	switch stepKey {
	case types.StepAWSKeySecretDelete:
		delete(journal.Resources, types.ResourceKeyKeySecret)
	}
}

// deleteStepResourceKey maps a delete step to its journal resource breadcrumb key.
func deleteStepResourceKey(stepKey string) string {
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
	case types.StepAWSDeleteListenerHTTPS:
		return types.ResourceKeyListenerHTTPS
	case types.StepAWSDeleteListenerHTTP:
		return types.ResourceKeyListenerHTTP
	case types.StepAWSDeleteTargetGroup:
		return types.ResourceKeyTargetGroup
	case types.StepAWSDeleteALB:
		return types.ResourceKeyALB
	case types.StepAWSDeleteSecurityGroups:
		return types.ResourceKeySecGroupALB
	case types.StepAWSDeleteRouteTablesPublic:
		return types.ResourceKeyRouteTable
	case types.StepAWSDeleteVPC:
		return types.ResourceKeyVPC
	default:
		return ""
	}
}

func deleteStepResourceStripped(journal *state.AWSDeployJournal, stepKey string) bool {
	if journal == nil || journal.Operation != state.OperationDelete {
		return false
	}
	resourceKey := deleteStepResourceKey(stepKey)
	if resourceKey == "" {
		return false
	}
	if journal.Resources == nil {
		return false
	}
	_, present := journal.Resources[resourceKey]
	return !present && len(journal.Resources) > 0
}

func stripNetworkJournalResourcesForDeleteStep(journal *state.AWSDeployJournal, stepKey string) {
	if journal == nil {
		return
	}
	if journal.Resources == nil {
		journal.Resources = map[string]state.AWSDeployResource{}
	}
	switch stepKey {
	case types.StepAWSDeleteListenerHTTPS:
		delete(journal.Resources, types.ResourceKeyListenerHTTPS)
	case types.StepAWSDeleteListenerHTTP:
		delete(journal.Resources, types.ResourceKeyListenerHTTP)
	case types.StepAWSDeleteTargetGroup:
		delete(journal.Resources, types.ResourceKeyTargetGroup)
	case types.StepAWSDeleteALB:
		delete(journal.Resources, types.ResourceKeyALB)
	case types.StepAWSDeleteSecurityGroups:
		delete(journal.Resources, types.ResourceKeySecGroupALB)
		delete(journal.Resources, types.ResourceKeySecGroupBase)
	case types.StepAWSDeleteNATGateway:
		stripIndexedJournalResourceKeys(journal.Resources, types.ResourceKeyNATGateway)
		stripIndexedJournalResourceKeys(journal.Resources, types.ResourceKeyNATEIP)
	case types.StepAWSDeleteRouteTablesPrivate:
		stripIndexedJournalResourceKeys(journal.Resources, types.ResourceKeyRouteTablePrivate)
	case types.StepAWSDeleteRouteTablesPublic:
		delete(journal.Resources, types.ResourceKeyRouteTable)
	case types.StepAWSDeleteSubnetsPublic:
		stripIndexedJournalResourceKeys(journal.Resources, types.ResourceKeySubnetPublic)
	case types.StepAWSDeleteSubnetsPrivate:
		stripIndexedJournalResourceKeys(journal.Resources, types.ResourceKeySubnetPrivate)
	case types.StepAWSDeleteVPC:
		delete(journal.Resources, types.ResourceKeyVPC)
		delete(journal.Resources, types.ResourceKeyIGW)
	case types.StepAWSDeleteStagingBucket:
		delete(journal.Resources, types.ResourceKeyStagingBucket)
	}
}
