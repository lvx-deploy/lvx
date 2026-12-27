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
	"strings"
	"time"

	"lvx-deploy/internal/clioutput"
	"lvx-deploy/internal/types/state"
)

func (r *Renderer) beginComponent(key string) {
	if r.componentStartTimes == nil {
		r.componentStartTimes = make(map[string]time.Time)
	}
	r.componentStartTimes[key] = r.now()
	r.activeComponentKey = key
	if r.deployFooterActive {
		r.ensureDeployFooterHeartbeat()
		r.redrawDeployFooter()
	}
}

func (r *Renderer) componentElapsed(key string) time.Duration {
	if t, ok := r.componentStartTimes[key]; ok {
		return r.now().Sub(t)
	}
	return 0
}

func (r *Renderer) clearComponent(key string) {
	if r.activeComponentKey == key {
		r.activeComponentKey = ""
		if r.deployFooterActive {
			r.redrawDeployFooter()
		}
	}
	delete(r.componentStartTimes, key)
}

func (r *Renderer) clearActiveComponentWithPrefix(prefix string) {
	if r.activeComponentKey == "" || !strings.HasPrefix(r.activeComponentKey, prefix) {
		return
	}
	r.clearComponent(r.activeComponentKey)
}

func (r *Renderer) deployElapsed() time.Duration {
	if r.deployStartedAt.IsZero() {
		return 0
	}
	return r.now().Sub(r.deployStartedAt)
}

func (r *Renderer) printTimedSuccess(label string, dur time.Duration, details ...string) {
	body := fmt.Sprintf("%-*s %s", 40, label, formatWatchElapsed(dur))
	r.pauseDeployFooter()
	r.printStreamStatus(clioutput.CheckboxSuccess, body)
	for _, detail := range details {
		if detail != "" {
			r.printIndentedStreamLine(detail)
		}
	}
	r.endStreamBlock()
	r.resumeDeployFooter()
}

func imageBuildDuration(si state.Image, fallback time.Duration) time.Duration {
	if si.Build.StartedAt != nil && si.Build.CompletedAt != nil {
		return si.Build.CompletedAt.Sub(*si.Build.StartedAt)
	}
	return fallback
}

func watchPhaseCompleteLabel(kind watchFooterKind) string {
	switch kind {
	case watchFooterModelStaging:
		return "Model staging complete"
	case watchFooterImageBuild:
		return "Image build complete"
	case watchFooterBootstrap:
		return "Service startup complete"
	case watchFooterASGDelete:
		return "ASG deletion complete"
	default:
		return ""
	}
}

func (r *Renderer) printWatchPhaseComplete(kind watchFooterKind) {
	label := watchPhaseCompleteLabel(kind)
	if label == "" {
		return
	}
	dur := r.now().Sub(r.watchPhaseStartedAt)
	body := fmt.Sprintf("%-*s %s", 40, label, formatWatchElapsed(dur))
	r.pauseDeployFooter()
	r.printStreamStatusLine(clioutput.CheckboxSuccess, body)
	r.resumeDeployFooter()
	r.watchPhaseReported = true
}

func serviceComponentKey(name string) string {
	return "service:" + name
}

func endpointComponentKey(name string) string {
	return "endpoint:" + name
}

func keyComponentKey(name string) string {
	return "key:" + name
}

func stagingTaskComponentKey(taskID string) string {
	return "staging-task:" + taskID
}

func imageBuildComponentKey(imageID string) string {
	return "image-build:" + imageID
}

func modelComponentKey(name string) string {
	return "model:" + name
}

func imageComponentKey(name string) string {
	return "image:" + name
}

func networkDeleteComponentKey(name string) string {
	return "network-delete:" + name
}

func dockerHubCredentialsComponentKey() string {
	return "credentials:docker-hub"
}

func huggingFaceCredentialsComponentKey() string {
	return "credentials:hugging-face"
}

func lvxAuthUploadComponentKey() string {
	return "lvx-auth-upload"
}
