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

package image

import (
	"context"
	"fmt"
	"strings"

	"lvx-deploy/internal/clioutput"
	"lvx-deploy/internal/inferencepolicy"
	"lvx-deploy/internal/instance"
	"lvx-deploy/internal/staging/readiness"
	"lvx-deploy/internal/types"
	"lvx-deploy/internal/types/plan"
)

// AddPostMessages returns user-facing hints after a successful image add.
func (h *Handler) AddPostMessages(ctx context.Context, project *types.Project, img plan.Image, addOpts *ImageAddOptions) []clioutput.Message {
	var msgs []clioutput.Message
	if addOpts != nil {
		msgs = append(msgs, modelPipelinePolicyNotices(
			img,
			strings.TrimSpace(addOpts.Runtime) != "",
			inferencepolicy.ActionCreate,
		)...)
		msgs = append(msgs, runtimeVersionPolicyNotices(
			img,
			addOpts.Runtime,
			inferencepolicy.ActionCreate,
		)...)
	}
	if msg, ok := addBuildPipelineHint(project, img); ok {
		msgs = append(msgs, msg)
	}
	if msg, ok := instance.ImageSoftSizingMessage(img); ok {
		msgs = append(msgs, msg)
	}
	var saved []string
	if addOpts != nil {
		saved = addOpts.appliedFixes
		if len(addOpts.RuntimeArgs) > 0 {
			msgs = append(msgs, runtimeArgsHint())
		}
	}
	return append(msgs, tuningHints(img, saved)...)
}

// EditPostMessages returns user-facing hints after a successful image edit.
func (h *Handler) EditPostMessages(_ *types.Project, img plan.Image, editOpts *ImageEditOptions) []clioutput.Message {
	if editOpts == nil || (!editOpts.ModelSet && !editOpts.RuntimeSet && !editOpts.InstanceTypeSet && !editOpts.tuningChanged()) {
		return nil
	}
	var messages []clioutput.Message
	runtimeExplicit := editOpts.RuntimeSet || !editOpts.ModelSet
	messages = append(messages, modelPipelinePolicyNotices(
		img,
		runtimeExplicit,
		inferencepolicy.ActionUpdate,
	)...)
	messages = append(messages, runtimeVersionPolicyNotices(
		img,
		editOpts.Runtime,
		inferencepolicy.ActionUpdate,
	)...)
	if msg, ok := instance.ImageSoftSizingMessage(img); ok {
		messages = append(messages, msg)
	}
	if len(editOpts.RuntimeArgs) > 0 {
		messages = append(messages, runtimeArgsHint())
	}
	return messages
}

func runtimeArgsHint() clioutput.Message {
	return clioutput.InfoHintMessage("image.runtime.args", "Runtime arguments", "Review runtime arguments with lvx plan. The runtime checks them during a billable build. Keep secrets out of arguments.")
}

func addBuildPipelineHint(project *types.Project, img plan.Image) (clioutput.Message, bool) {
	if !imageNeedsBuildWork(project, img) {
		return clioutput.Message{}, false
	}

	return clioutput.DefaultMessageRegistry.Get(
		clioutput.InfoImageBuildHint,
		"",
	), true
}

func imageNeedsBuildWork(project *types.Project, img plan.Image) bool {
	if !readiness.ImageBuildModelReady(img, project.Assets.StateModels) {
		return true
	}
	if !readiness.ImageBuildRuntimeReady(img) {
		return true
	}
	return false
}

func tuningHints(img plan.Image, details []string) []clioutput.Message {
	r := img.Resolved
	if r == nil || len(details) == 0 {
		return nil
	}
	title := fmt.Sprintf("Applied configuration fixes for %s with %s@%s on %s.", displayModelRef(r.Model), r.Runtime.Type, r.Runtime.Tag, img.InstanceType)
	return []clioutput.Message{clioutput.InfoHintMessage("image.fix.applied", "Configuration fixes", title+"\n"+strings.Join(details, "\n"))}
}
