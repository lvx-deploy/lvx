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

package endpoint

import (
	"strings"

	"lvx-deploy/internal/types"
)

func buildEndpointStepReadiness(observed ObservedEndpointState, endpoint types.Endpoint, edgeRoutingCurrent, listenerRuleTargetDrift bool) map[string]bool {
	hostname := strings.TrimSpace(endpoint.Plan.Hostname)
	https := hostname != ""

	// verify_service is cheap (local checks) and must re-run every deploy so a
	// linked service that left ACTIVE is caught before rule creation.
	readiness := map[string]bool{
		types.StepAWSEndpointDeployStart:        true,
		types.StepAWSEndpointVerifyService:      false,
		types.StepAWSEndpointDeleteStart:        true,
		types.StepAWSEndpointListenerRuleDelete: observed.ListenerRule.ARN == "",
		types.StepAWSEndpointCertificateRelease: false, // evaluated at delete via ReleaseCertificate
	}

	listenerRulePresent := edgeRoutingCurrent && observed.ListenerRule.ARN != ""
	routingCurrent := listenerRulePresent && !listenerRuleTargetDrift
	readiness[types.StepAWSEndpointListenerRuleCreate] = listenerRulePresent
	readiness[types.StepAWSEndpointListenerRuleRetarget] = !listenerRuleTargetDrift

	if https {
		certIssued := strings.EqualFold(observed.CertificateStatus, "ISSUED") && observed.CertificateARN != ""
		readiness[types.StepAWSEndpointCertificateRequest] = observed.CertificateARN != ""
		// Always re-enter wait until issued so soft-stop resumes correctly.
		readiness[types.StepAWSEndpointCertificateWaitValidation] = certIssued
		readiness[types.StepAWSEndpointListenerHTTPSEnsure] = observed.HTTPSListenerARN != "" && certIssued
		// DNS verify must re-run until hostname resolves; URL alone is not enough.
		readiness[types.StepAWSEndpointDNSVerify] = observed.DNSMatches
		readiness[types.StepAWSEndpointURLRecord] = strings.TrimSpace(observed.URL) != "" && strings.HasPrefix(strings.ToLower(observed.URL), "https://")
		readiness[types.StepAWSEndpointDeployComplete] = routingCurrent &&
			readiness[types.StepAWSEndpointDNSVerify] &&
			readiness[types.StepAWSEndpointURLRecord]
	} else {
		readiness[types.StepAWSEndpointURLRecord] = strings.TrimSpace(observed.URL) != ""
		readiness[types.StepAWSEndpointDeployComplete] = routingCurrent &&
			readiness[types.StepAWSEndpointURLRecord]
	}

	readiness[types.StepAWSEndpointDeleteComplete] = readiness[types.StepAWSEndpointListenerRuleDelete]
	return readiness
}
