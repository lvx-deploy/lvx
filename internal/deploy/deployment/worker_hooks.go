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

// Model staging worker launch steps. Progress labels come from output.StepProgressLabel.
const (
	ModelStagingWorkerStepIAM = "Ensure staging worker IAM"
	ModelStagingWorkerStepSG  = "Ensure staging worker security group"
	ModelStagingWorkerStepEC2 = "Launch ephemeral EC2 instance"
)

const (
	// WorkerLaunchFailoverCapacity is set when the worker started in another subnet
	// because the primary subnet had no instance capacity.
	WorkerLaunchFailoverCapacity = "capacity"
	// WorkerLaunchFailoverAvailability is set when the worker started in another subnet
	// because the primary subnet's availability zone does not offer the instance type.
	WorkerLaunchFailoverAvailability = "availability"
)

// ModelStagingWorkerLaunchHooks reports live progress while a model staging worker launches.
// Nil hooks and nil funcs are safe to call.
type ModelStagingWorkerLaunchHooks struct {
	OnStart    func()
	OnStep     func(name string)
	OnStepDone func(name string)
	OnFailed   func(name, message string)
	OnLaunched func(usedSubnet, primarySubnet string)

	// LaunchFailover is WorkerLaunchFailoverCapacity or WorkerLaunchFailoverAvailability
	// when the instance started in a subnet other than the primary. Empty keeps the
	// capacity wording for a non-primary subnet.
	LaunchFailover string
}

// Start opens the launch phase.
func (h *ModelStagingWorkerLaunchHooks) Start() {
	if h != nil && h.OnStart != nil {
		h.OnStart()
	}
}

// Step marks one launch step as running.
func (h *ModelStagingWorkerLaunchHooks) Step(name string) {
	if h != nil && h.OnStep != nil {
		h.OnStep(name)
	}
}

// Done marks one launch step complete.
func (h *ModelStagingWorkerLaunchHooks) Done(name string) {
	if h != nil && h.OnStepDone != nil {
		h.OnStepDone(name)
	}
}

// Fail marks one launch step failed. The caller still returns the error.
func (h *ModelStagingWorkerLaunchHooks) Fail(name, message string) {
	if h != nil && h.OnFailed != nil {
		h.OnFailed(name, message)
	}
}

// Launched prints the phase result after the instance exists.
func (h *ModelStagingWorkerLaunchHooks) Launched(usedSubnet, primarySubnet string) {
	if h != nil && h.OnLaunched != nil {
		h.OnLaunched(usedSubnet, primarySubnet)
	}
}
