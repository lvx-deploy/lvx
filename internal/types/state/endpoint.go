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

package state

type Endpoint struct {
	Component `yaml:",inline" json:",inline"`

	Status    EndpointStatus    `json:"status" yaml:"status"`
	WaitingOn EndpointWaitingOn `json:"waiting_on,omitempty" yaml:"waiting_on,omitempty"`

	AWS *EndpointAWS `json:"aws,omitempty" yaml:"aws,omitempty"`
}

type EndpointStatus string

const (
	EndpointStatusActive   EndpointStatus = "ACTIVE"
	EndpointStatusDisabled EndpointStatus = "DISABLED"
	EndpointStatusError    EndpointStatus = "ERROR"
	EndpointStatusCreating EndpointStatus = "CREATING"
	EndpointStatusUpdating EndpointStatus = "UPDATING"
	EndpointStatusDeleting EndpointStatus = "DELETING"
	EndpointStatusWaiting  EndpointStatus = "WAITING"
)

// EndpointWaitingOn describes the external dependency blocking a WAITING endpoint.
type EndpointWaitingOn string

const (
	EndpointWaitingOnDNSValidation EndpointWaitingOn = "DNS_VALIDATION"
	EndpointWaitingOnEndpointDNS   EndpointWaitingOn = "ENDPOINT_DNS"
)

type EndpointAWS struct {
	URL             string `json:"url" yaml:"url"`
	Hostname        string `json:"hostname,omitempty" yaml:"hostname,omitempty"`
	TargetHostname  string `json:"target_hostname" yaml:"target_hostname"`
	PathPrefix      string `json:"path_prefix,omitempty" yaml:"path_prefix,omitempty"`
	TargetGroupARN  string `json:"target_group_arn,omitempty" yaml:"target_group_arn,omitempty"`
	CertificateARN  string `json:"certificate_arn,omitempty" yaml:"certificate_arn,omitempty"`
	ListenerARN     string `json:"listener_arn" yaml:"listener_arn"`
	ListenerRuleARN string `json:"listener_rule_arn" yaml:"listener_rule_arn"`
	// Previous services retain the endpoint's current policy while ALB routing
	// propagates. The mapping is persisted before a target switch so retries do
	// not discard it.
	CutoverPreviousServices []string          `json:"cutover_previous_services,omitempty" yaml:"cutover_previous_services,omitempty"`
	DeployJournal           *AWSDeployJournal `json:"deploy_journal,omitempty" yaml:"deploy_journal,omitempty"`
}
