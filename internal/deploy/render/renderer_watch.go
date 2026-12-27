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
	"time"

	"lvx-deploy/internal/clioutput"
	"lvx-deploy/internal/clioutput/styles"
)

func watchItemKey(serviceID, serviceName string) string {
	if serviceID != "" {
		return serviceID
	}
	return serviceName
}

func formatWatchTransitionLine(sty *styles.Styles, at time.Time, serviceName, activeLabel, doneLabel string, done bool, suffixParts ...string) string {
	styledStatus := clioutput.InfoLine(sty, activeLabel)
	if done {
		styledStatus = clioutput.SuccessLine(sty, doneLabel)
	}
	line := fmt.Sprintf("%s  %-22s %s", at.Format("15:04:05"), serviceName, styledStatus)
	for _, part := range suffixParts {
		if part == "" {
			continue
		}
		line += "   " + part
	}
	return line + "\n"
}

func updateWatchTransitions[T any](
	r *Renderer,
	startFn func(),
	statuses []T,
	itemKey func(T) string,
	signature func(T) string,
	formatLine func(time.Time, T) string,
) {
	if r.transitionLast == nil {
		startFn()
	}
	r.pauseDeployFooter()
	now := r.now()
	for _, st := range statuses {
		key := itemKey(st)
		sig := signature(st)
		if prev, ok := r.transitionLast[key]; ok && prev == sig {
			continue
		}
		r.transitionLast[key] = sig
		r.printStreamTransitionLine(formatLine(now, st))
	}
	r.flushWatchFooterAfterContent()
}

func formatASGDeletionTransitionLine(sty *styles.Styles, at time.Time, st deployment.ServiceASGDeletionStatus) string {
	var suffixParts []string
	if !st.Gone && st.Instances > 0 {
		suffixParts = append(suffixParts, fmt.Sprintf("%d instance(s)", st.Instances))
	}
	if st.Summary != "" {
		suffixParts = append(suffixParts, st.Summary)
	}
	return formatWatchTransitionLine(sty, at, st.ServiceName, "DELETING", "DELETED", st.Gone, suffixParts...)
}

func (r *Renderer) formatBootstrapTransitionLine(at time.Time, st deployment.ServiceBootstrapStatus) string {
	var suffixParts []string
	if st.Total > 0 || st.Summary != "" {
		required := st.Required
		if required <= 0 {
			required = st.Total
		}
		suffixParts = append(suffixParts, fmt.Sprintf("%d/%d instances healthy", st.Healthy, required))
		if st.Total != required {
			suffixParts = append(suffixParts, fmt.Sprintf("%d registered", st.Total))
		}
	}
	if detail := r.bootstrapHealthDetail(st); detail != "" {
		suffixParts = append(suffixParts, detail)
	}
	return formatWatchTransitionLine(r.sty, at, st.ServiceName, "DEPLOYING", "HEALTHY", st.Ready, suffixParts...)
}
