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

import "time"

// ServiceBootstrapTimeout is the shared readiness deadline for service watches.
const ServiceBootstrapTimeout = 85 * time.Minute

// ServiceDeployment contains metadata about a deployed service.
type ServiceDeployment struct {
	Provider    string            `json:"provider"`
	ServiceID   string            `json:"service_id"`
	ServiceName string            `json:"service_name"`
	Region      string            `json:"region,omitempty"` // AWS region where the service runs
	Resources   map[string]string `json:"resources"`        // Provider-specific resource IDs
	CreatedAt   string            `json:"created_at"`
	UpdatedAt   string            `json:"updated_at"`

	// ListenerARN is injected by the orchestrator on delete so the deployer can
	// discover and remove service listener rules when journal resources are absent.
	ListenerARN string `json:"listener_arn,omitempty"`

	// ProvisionRequiresBootstrap is set after provision-only deploy. When false,
	// an ACTIVE service UPDATE did not change instance capacity (e.g. target-only).
	ProvisionRequiresBootstrap bool `json:"provision_requires_bootstrap,omitempty"`
}

// ServiceDeployStepObserver is called by the deployer for each step transition.
type ServiceDeployStepObserver func(event StepEvent) error

// ServiceDeployMode controls which deploy steps the service deployer runs.
type ServiceDeployMode int

const (
	// ServiceDeployModeFull runs all provision and bootstrap steps in one pass.
	ServiceDeployModeFull ServiceDeployMode = iota
	// ServiceDeployModeProvisionOnly runs through ASG create and stops before bootstrap
	// listener rule / wait_instance steps.
	ServiceDeployModeProvisionOnly
	// ServiceDeployModeBootstrapOnly runs wait_instance and wait_ready (provision steps skipped via audit).
	ServiceDeployModeBootstrapOnly
	// ServiceDeployModeBootstrapRoutingOnly creates the ephemeral bootstrap listener rule
	// so ELB target health works before any user-facing endpoint exists.
	ServiceDeployModeBootstrapRoutingOnly
)

// ServiceDeleteMode controls which delete steps the service deployer runs.
type ServiceDeleteMode int

const (
	// ServiceDeleteModeFull runs ASG delete (with wait) and all dependent teardown steps.
	ServiceDeleteModeFull ServiceDeleteMode = iota
	// ServiceDeleteModeInitiateASG issues ForceDelete for the ASG and leaves that step
	// running so the orchestrator can wait across services before finishing dependents.
	ServiceDeleteModeInitiateASG
)

// ServiceTargetHealthSnapshot summarizes ELB target health for bootstrap watch UI.
type ServiceTargetHealthSnapshot struct {
	Healthy               int
	Total                 int
	Summary               string
	RawSummary            string   // ALB state/reason detail for verbose bootstrap output
	InstanceIDs           []string // non-draining targets observed as bootstrap candidates
	UnusedCount           int      // targets in unused / Target.NotInUse
	UnhealthyFailedChecks int      // targets unhealthy with Target.FailedHealthChecks
}

// ServiceASGDeletionSnapshot summarizes ASG teardown progress for the delete watch UI.
type ServiceASGDeletionSnapshot struct {
	Gone          bool
	InstanceCount int
	Summary       string
}
