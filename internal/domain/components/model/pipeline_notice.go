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

package model

import (
	"context"
	"slices"
	"strings"

	"lvx-deploy/internal/clioutput"
	"lvx-deploy/internal/inferencepolicy"
	"lvx-deploy/internal/types"
	"lvx-deploy/internal/types/plan"
)

func (h *Handler) AddPostMessages(_ context.Context, _ *types.Project, model plan.Model, _ *ModelAddOptions) []clioutput.Message {
	return unsupportedPipelineMessages(model.Resolved)
}

func (h *Handler) EditPostMessages(_ *types.Project, model plan.Model, opts *ModelEditOptions) []clioutput.Message {
	if !opts.SourceRefSet {
		return nil
	}
	return unsupportedPipelineMessages(model.Resolved)
}

func unsupportedPipelineMessages(resolution *plan.ModelResolution) []clioutput.Message {
	if resolution == nil {
		return nil
	}
	hf := resolution.Source.HuggingFace
	if hf == nil {
		return nil
	}
	if inferencepolicy.KnownMultimodal(resolution.Source) {
		return nil
	}
	input := inferencepolicy.Input{
		Runtime: inferencepolicy.Runtime{ID: inferencepolicy.RuntimeVLLM, Explicit: true},
		Model:   inferencepolicy.Model{PipelineMetadataAvailable: strings.TrimSpace(hf.PipelineTag) != "", PipelineTag: hf.PipelineTag},
		Action:  inferencepolicy.ActionCreate,
	}
	if slices.Contains(inferencepolicy.Classify(input).Reasons, inferencepolicy.ReasonPipelineOutsideScope) {
		return []clioutput.Message{clioutput.DefaultMessageRegistry.Get(clioutput.WarnModelPipelineOutsideScope)}
	}
	return nil
}
