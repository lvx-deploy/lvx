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

package render

import (
	"fmt"

	"lvx-deploy/internal/clioutput"
	"lvx-deploy/internal/deploy/deployment"
	"lvx-deploy/internal/types/state"
)

const modelStagingWorkerLaunchTitle = "Launching Ephemeral Worker"

func modelStagingWorkerComponentKey() string {
	return "model-staging-worker"
}

func modelStagingWorkerStepKey(name string) string {
	return "model-staging-worker|" + name
}

// ModelStagingWorkerLaunchHooks returns progress hooks for a model staging worker launch.
func (r *Renderer) ModelStagingWorkerLaunchHooks() *deployment.ModelStagingWorkerLaunchHooks {
	if r == nil {
		return nil
	}
	hooks := &deployment.ModelStagingWorkerLaunchHooks{
		OnStart:    r.beginModelStagingWorkerLaunch,
		OnStep:     r.onModelStagingWorkerStep,
		OnStepDone: r.onModelStagingWorkerStepDone,
		OnFailed:   r.onModelStagingWorkerStepFailed,
	}
	hooks.OnLaunched = func(usedSubnet, primarySubnet string) {
		r.onModelStagingWorkerLaunched(usedSubnet, primarySubnet, hooks.LaunchFailover)
	}
	return hooks
}

func (r *Renderer) beginModelStagingWorkerLaunch() {
	if r == nil || r.modelStagingWorkerLaunchOpen {
		return
	}
	r.printSectionHeading(modelStagingWorkerLaunchTitle)
	r.beginComponent(modelStagingWorkerComponentKey())
	r.modelStagingWorkerLaunchOpen = true
}

func (r *Renderer) finishModelStagingWorkerLaunch() {
	if r == nil || !r.modelStagingWorkerLaunchOpen {
		return
	}
	r.clearComponent(modelStagingWorkerComponentKey())
	r.modelStagingWorkerLaunchOpen = false
}

func (r *Renderer) onModelStagingWorkerStep(name string) {
	r.beginModelStagingWorkerLaunch()
	r.printStepEvent("", modelStagingWorkerStepKey(name), name, state.StatusRunning, "", "")
}

func (r *Renderer) onModelStagingWorkerStepDone(name string) {
	r.printStepEvent("", modelStagingWorkerStepKey(name), name, state.StatusSuccess, "", "")
}

func (r *Renderer) onModelStagingWorkerStepFailed(name, message string) {
	r.beginModelStagingWorkerLaunch()
	r.printStepEvent("", modelStagingWorkerStepKey(name), name, state.StatusFailed, "", firstLineError(message))
	r.finishModelStagingWorkerLaunch()
}

func (r *Renderer) onModelStagingWorkerLaunched(usedSubnet, primarySubnet, failover string) {
	r.beginModelStagingWorkerLaunch()
	r.pauseDeployFooter()
	r.printStreamStatusEnd(clioutput.CheckboxSuccess, modelStagingWorkerLaunchedLine(usedSubnet, primarySubnet, failover))
	r.resumeDeployFooter()
	r.finishModelStagingWorkerLaunch()
}

func modelStagingWorkerLaunchedLine(usedSubnet, primarySubnet, failover string) string {
	if usedSubnet == "" {
		return "Model staging worker launched"
	}
	body := fmt.Sprintf("Model staging worker launched in subnet %s", usedSubnet)
	if primarySubnet != "" && primarySubnet != usedSubnet {
		if failover == deployment.WorkerLaunchFailoverAvailability {
			body += fmt.Sprintf(" (primary %s is in an availability zone that does not offer this instance type)", primarySubnet)
		} else {
			body += fmt.Sprintf(" (primary %s lacked instance capacity)", primarySubnet)
		}
	}
	return body
}
