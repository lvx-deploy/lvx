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
	"lvx-deploy/internal/clioutput"
	"lvx-deploy/internal/staging/cloudwatch"
	"lvx-deploy/internal/types/common"
)

// WithAWSRegion sets the project AWS region used for deploy console links.
func (r *Renderer) WithAWSRegion(region string) *Renderer {
	if r != nil {
		r.awsRegion = region
	}
	return r
}

func (r *Renderer) resetStagingCloudWatchPrinted() {
	if r.stagingCloudWatchPrinted == nil {
		r.stagingCloudWatchPrinted = make(map[string]struct{})
		return
	}
	clear(r.stagingCloudWatchPrinted)
}

// printImageBuildLogs links the shared log group once, before build progress.
// The group includes every image task and worker, including replacement workers.
func (r *Renderer) printImageBuildLogs(group string) {
	if !r.verbose {
		return
	}
	const key = "verbose:image-builds"
	if _, seen := r.stagingCloudWatchPrinted[key]; seen {
		return
	}
	url := cloudwatch.LogGroupDeepLink(r.awsRegion, group)
	if url == "" {
		return
	}
	if r.stagingCloudWatchPrinted == nil {
		r.stagingCloudWatchPrinted = make(map[string]struct{})
	}
	r.stagingCloudWatchPrinted[key] = struct{}{}
	msg := clioutput.DefaultMessageRegistry.Get(clioutput.InfoImageBuildLogs, url)
	_ = r.stream.Block(r.sty.Muted(msg.Details))
}

func (r *Renderer) printStagingCloudWatchLink(dedupeKey string, task *common.StagingTask, worker *common.StagingWorkerSnapshot, verboseOnly bool) {
	if r == nil || (verboseOnly && !r.verbose) {
		return
	}
	region := r.awsRegion
	if region == "" {
		return
	}
	group, stream := cloudwatch.ResolveLogLink(task, worker)
	line := cloudwatch.FormatLinkLabel(task, region, group, stream)
	if line == "" {
		return
	}
	if dedupeKey != "" {
		if r.stagingCloudWatchPrinted == nil {
			r.stagingCloudWatchPrinted = make(map[string]struct{})
		}
		if _, seen := r.stagingCloudWatchPrinted[dedupeKey]; seen {
			return
		}
		r.stagingCloudWatchPrinted[dedupeKey] = struct{}{}
	}
	r.pauseDeployFooter()
	r.printIndentedStreamLine(line)
	r.resumeDeployFooter()
}
