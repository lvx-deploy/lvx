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

package deployment

import (
	"lvx-deploy/internal/types/state"
)

// EndpointDeployMode controls which endpoint deploy steps run in a single invocation.
type EndpointDeployMode int

const (
	// EndpointDeployModeFull runs the complete endpoint deploy path.
	EndpointDeployModeFull EndpointDeployMode = iota
	// EndpointDeployModeBootstrapRouting wires the service target group to the shared
	// ALB listener so service bootstrap can observe ELB target health before the
	// linked service reaches ACTIVE.
	EndpointDeployModeBootstrapRouting
	// EndpointDeployModePreServiceRewire runs listener rule + URL (and HTTPS cert/DNS
	// steps when needed) before the linked service is ACTIVE, e.g. after edge recreate
	// while the service is still ERROR/DEPLOYING from a prior bootstrap attempt.
	EndpointDeployModePreServiceRewire
)

// EndpointDeployStepObserver is called by the deployer for each step transition.
type EndpointDeployStepObserver func(event StepEvent) error

// EndpointDeployment contains metadata about a deployed endpoint.
type EndpointDeployment struct {
	Provider        string                   `json:"provider"`
	EndpointID      string                   `json:"endpoint_id"`
	EndpointName    string                   `json:"endpoint_name"`
	Region          string                   `json:"region,omitempty"`
	URL             string                   `json:"url"` // Public endpoint URL
	Hostname        string                   `json:"hostname,omitempty"`
	ListenerARN     string                   `json:"listener_arn,omitempty"`
	ListenerRuleARN string                   `json:"listener_rule_arn,omitempty"`
	TargetGroupARN  string                   `json:"target_group_arn,omitempty"`
	CertificateARN  string                   `json:"certificate_arn,omitempty"`
	TargetHostname  string                   `json:"target_hostname,omitempty"`
	PathPrefix      string                   `json:"path_prefix,omitempty"`
	Status          state.EndpointStatus     `json:"status,omitempty"`
	WaitingOn       state.EndpointWaitingOn  `json:"waiting_on,omitempty"`
	DNSInstructions *EndpointDNSInstructions `json:"dns_instructions,omitempty"`
	// ReleaseCertificate is set by the orchestrator on delete when no other
	// non-deleting endpoint still uses this hostname (shared-cert refcount).
	ReleaseCertificate bool              `json:"release_certificate,omitempty"`
	Resources          map[string]string `json:"resources"`
	CreatedAt          string            `json:"created_at"`
	UpdatedAt          string            `json:"updated_at"`
}

// EndpointDNSInstructions carries user-facing DNS records required to continue deploy.
type EndpointDNSInstructions struct {
	Kind        string `json:"kind"` // DNS_VALIDATION | ENDPOINT_DNS
	Hostname    string `json:"hostname,omitempty"`
	RecordType  string `json:"record_type,omitempty"`
	RecordName  string `json:"record_name,omitempty"`
	RecordValue string `json:"record_value,omitempty"`
	Message     string `json:"message,omitempty"`
}

// EndpointWaiting is returned (via errors.As) when deploy successfully soft-stopped
// waiting on an external dependency. Deploy returns (deployment, nil) after handling it;
// callers should not treat it as a hard failure.
type EndpointWaiting struct {
	WaitingOn state.EndpointWaitingOn
	Message   string
}

func (e *EndpointWaiting) Error() string {
	if e == nil {
		return ""
	}
	if e.Message != "" {
		return e.Message
	}
	return "endpoint deploy waiting on external action: " + string(e.WaitingOn)
}
