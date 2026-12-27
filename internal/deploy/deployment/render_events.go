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

import "lvx-deploy/internal/types/state"

// PendingEndpointAction is a soft-stopped endpoint that still needs external DNS work.
type PendingEndpointAction struct {
	Name            string
	WaitingOn       state.EndpointWaitingOn
	DNSInstructions *EndpointDNSInstructions
}

// DeferredKeyAction is a key deploy intentionally skipped until its endpoint is ACTIVE.
type DeferredKeyAction struct {
	KeyName string
	Reason  string
}

// ServiceDeploySuccessInfo carries user-facing service deploy output.
type ServiceDeploySuccessInfo struct {
	ServiceID string
	ASGName   string // recorded resource name; never a generated prediction
}

// EndpointDeploySuccessInfo carries user-facing endpoint deploy output.
type EndpointDeploySuccessInfo struct {
	BaseURL         string
	RequiresAuth    bool
	APIKeyToken     string // empty uses $API_KEY in the curl example
	SuppressTryCurl bool   // skip curl for a stopped service or defer it to a key deploy
}

// KeyDeploySuccessInfo carries user-facing key deploy output.
type KeyDeploySuccessInfo struct {
	KeyName         string
	Token           string
	EndpointBaseURL string // empty omits the curl example
	RequiresAuth    bool
}

// ServiceBootstrapStatus is a single service row in the bootstrap watch block.
type ServiceBootstrapStatus struct {
	ServiceID             string
	ServiceName           string
	Healthy               int
	Total                 int
	Required              int
	Summary               string
	RawSummary            string
	Ready                 bool
	InstanceIDs           []string
	UnusedCount           int
	UnhealthyFailedChecks int
}

// ServiceASGDeletionStatus is a single service row in the ASG delete watch block.
type ServiceASGDeletionStatus struct {
	ServiceID   string
	ServiceName string
	Gone        bool
	Instances   int
	Summary     string
}
