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
	"lvx-deploy/internal/deploy/deployment"
	"strings"
	"time"

	"lvx-deploy/internal/clioutput"
	"lvx-deploy/internal/types/state"
)

func (r *Renderer) logStepSuccessIfSlow(ts, imperative, trackKey string) {
	dur := r.stepDuration(trackKey)
	if !clioutput.LogProgressStepSuccess(dur) {
		return
	}
	outcome := clioutput.StepOutcomeLabel(imperative)
	body := fmt.Sprintf("%s  %s", outcome, formatWatchElapsed(dur))
	r.printStepLogLine(ts, clioutput.StatusLine(r.sty, clioutput.CheckboxSuccess, body))
}

func (r *Renderer) printStepEvent(prefix, stepKey, stepName string, status state.Status, message, errMsg string) {
	r.printStepEventWithRetryGuidance(prefix, stepKey, stepName, status, message, errMsg, "Preserving created resources for retry")
}

func (r *Renderer) printDeleteStepEvent(prefix, stepKey, stepName string, status state.Status, message, errMsg string) {
	r.printStepEventWithRetryGuidance(prefix, stepKey, stepName, status, message, errMsg, "Partial deletion state saved for retry")
}

func (r *Renderer) printStepEventWithRetryGuidance(prefix, stepKey, stepName string, status state.Status, message, errMsg, retryMessage string) {
	if r.stepStartTimes == nil {
		r.stepStartTimes = make(map[string]time.Time)
	}
	ts := r.formatTimestamp()
	labelPrefix := prefix
	trackKey := stepTrackKey(prefix, stepKey)
	imperative := strings.TrimSpace(labelPrefix + stepName)

	switch status {
	case state.StatusRunning:
		if stepKey != "" {
			r.stepStartTimes[trackKey] = r.now()
			if r.deployFooterActive {
				r.ensureDeployFooterHeartbeat()
			}
		}
		r.printStepLogLine(ts, clioutput.StepProgressLabel(imperative))
	case state.StatusSuccess:
		r.logStepSuccessIfSlow(ts, imperative, trackKey)
	case state.StatusSkipped:
		if streamSuppressesAuditSkip(message) {
			return
		}
		line := clioutput.FormatStepSkippedLine(imperative, message)
		r.printStepLogLine(ts, clioutput.StatusLine(r.sty, clioutput.CheckboxSuccess, line))
	case state.StatusProgress:
		if message == "" {
			return
		}
		if r.verbose {
			r.printStepLogLine(ts, fmt.Sprintf("… %s%s", labelPrefix, message))
		}
	case state.StatusFailed:
		progress := clioutput.StepProgressLabel(imperative)
		progress = strings.TrimSuffix(progress, "…")
		r.pauseDeployFooter()
		r.printTimestampStreamLine(ts, clioutput.StatusLine(r.sty, clioutput.CheckboxFail, fmt.Sprintf("%s failed: %s", progress, errMsg)))
		r.printStreamStatusLine(clioutput.CheckboxWarn, retryMessage)
		r.printStreamStatusLine(clioutput.CheckboxInfo, "Run 'lvx deploy' again to continue")
		r.resumeDeployFooter()
	}
}

func (r *Renderer) stepDuration(trackKey string) time.Duration {
	if t, ok := r.stepStartTimes[trackKey]; ok {
		dur := r.now().Sub(t)
		delete(r.stepStartTimes, trackKey)
		return dur
	}
	return 0
}

func stepTrackKey(prefix, stepKey string) string {
	if prefix == "" {
		return stepKey
	}
	return prefix + "|" + stepKey
}

func (r *Renderer) formatTimestamp() string {
	return r.now().Format("15:04:05")
}

func (r *Renderer) printStepRunning(stepName string) {
	r.printStepEvent("", "", stepName, state.StatusRunning, "", "")
}

func (r *Renderer) SimulateGenericStep(stepKey, stepName string) {
	r.printStepEvent("", stepKey, stepName, state.StatusRunning, "", "")
	r.printStepEvent("", stepKey, stepName, state.StatusSuccess, "", "")
}

// SimulateImageBuildStep prints a dry-run step with a component prefix such as
// "name (id): " in front of the progress label.
func (r *Renderer) SimulateImageBuildStep(imageID, imageName, stepName string) {
	stepKey := imageID + "|" + stepName
	prefix := componentProgressPrefix(imageName, imageID)
	labeled := clioutput.StepProgressLabel(stepName)
	if prefix != "" {
		labeled = prefix + labeled
	}
	r.SimulateGenericStep(stepKey, labeled)
}

func (r *Renderer) SimulateNetworkStep(stepKey, stepName string) {
	r.OnStepEvent(deployment.StepEvent{StepKey: stepKey, StepName: stepName, Status: state.StatusRunning})
	r.OnStepEvent(deployment.StepEvent{StepKey: stepKey, StepName: stepName, Status: state.StatusSuccess})
}

func (r *Renderer) SimulateServiceStep(serviceName, stepKey, stepName string) {
	r.OnServiceStepEventLabeled(serviceName, deployment.StepEvent{StepKey: stepKey, StepName: stepName, Status: state.StatusRunning})
	r.OnServiceStepEventLabeled(serviceName, deployment.StepEvent{StepKey: stepKey, StepName: stepName, Status: state.StatusSuccess})
}

func (r *Renderer) SimulateEndpointStep(stepKey, stepName string) {
	r.OnEndpointStepEvent(deployment.StepEvent{StepKey: stepKey, StepName: stepName, Status: state.StatusRunning})
	r.OnEndpointStepEvent(deployment.StepEvent{StepKey: stepKey, StepName: stepName, Status: state.StatusSuccess})
}

func (r *Renderer) SimulateKeyStep(stepKey, stepName string) {
	r.OnKeyStepEvent(deployment.StepEvent{StepKey: stepKey, StepName: stepName, Status: state.StatusRunning})
	r.OnKeyStepEvent(deployment.StepEvent{StepKey: stepKey, StepName: stepName, Status: state.StatusSuccess})
}

func (r *Renderer) SimulateModelStep(stepKey, stepName string) {
	r.OnModelStepEvent(deployment.StepEvent{StepKey: stepKey, StepName: stepName, Status: state.StatusRunning})
	r.OnModelStepEvent(deployment.StepEvent{StepKey: stepKey, StepName: stepName, Status: state.StatusSuccess})
}

func (r *Renderer) SimulateImageStep(stepKey, stepName string) {
	r.OnImageStepEvent(deployment.StepEvent{StepKey: stepKey, StepName: stepName, Status: state.StatusRunning})
	r.OnImageStepEvent(deployment.StepEvent{StepKey: stepKey, StepName: stepName, Status: state.StatusSuccess})
}
