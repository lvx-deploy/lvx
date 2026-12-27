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

package service

import (
	"context"

	"lvx-deploy/internal/clioutput"
	"lvx-deploy/internal/instance"
	"lvx-deploy/internal/instancepolicy"
	"lvx-deploy/internal/servicescaling"
	"lvx-deploy/internal/types"
	"lvx-deploy/internal/types/plan"
	"lvx-deploy/internal/types/state"
)

// AddPostMessages returns model-size advisories for the selected service instance.
func (h *Handler) AddPostMessages(_ context.Context, project *types.Project, srv types.Service, opts *ServiceAddOptions) []clioutput.Message {
	var offerings instancepolicy.Snapshot
	if opts != nil {
		offerings = opts.instanceOfferings
	}
	msgs := serviceSizingPostMessages(project, srv, offerings)
	if srv.Plan.Scaling.MaxInstances > srv.Plan.Scaling.MinInstances {
		msgs = append(msgs, clioutput.DefaultMessageRegistry.Get(clioutput.WarnConcurrencyScaling))
	}
	return msgs
}

// EditPostMessages returns user-facing hints after a successful service edit.
func (h *Handler) EditPostMessages(project *types.Project, srv types.Service, editOpts *ServiceEditOptions) []clioutput.Message {
	if editOpts == nil {
		return nil
	}
	var msgs []clioutput.Message
	if editOpts.ConcurrencyTarget != nil || (scalingEditChanged(editOpts) && srv.Plan.Scaling.MaxInstances > srv.Plan.Scaling.MinInstances) {
		msgs = append(msgs, clioutput.DefaultMessageRegistry.Get(clioutput.WarnConcurrencyScaling))
	}
	if scalingEditChanged(editOpts) && srv.State.Status == state.ServiceStatusActive {
		kind := servicescaling.ClassifyActiveUpdate(srv.State.Status, srv.State.ReconciledScaling, srv.Plan.Scaling)
		switch kind {
		case servicescaling.UpdateChangeDownToZero,
			servicescaling.UpdateChangeUpFromZero,
			servicescaling.UpdateChangeUpWithBootstrap:
			if line := servicescaling.DeployEditHintLine(kind); line != "" {
				msgs = append(msgs, clioutput.DefaultMessageRegistry.Get(clioutput.InfoServiceScalingDeployHint, line))
			}
		}
	}
	if editOpts.ImageSet || editOpts.InstanceTypeSet {
		msgs = append(msgs, serviceSizingPostMessages(project, srv, editOpts.instanceOfferings)...)
	}
	return msgs
}

func serviceSizingPostMessages(project *types.Project, srv types.Service, offerings instancepolicy.Snapshot) []clioutput.Message {
	img, ok := imageForService(project, srv.Plan.ImageID)
	if !ok || img.Resolved == nil {
		return nil
	}
	var msgs []clioutput.Message
	if msg, ok := instance.ServiceInstanceOversizeWarning(img, srv.Plan.GPU, srv.Plan.InstanceType, offerings); ok {
		msgs = append(msgs, msg)
	}
	if msg, ok := instance.ServiceInstanceSizingMessage(
		img,
		srv.Plan.GPU,
		srv.Plan.InstanceType,
	); ok {
		msgs = append(msgs, msg)
	}
	return msgs
}

func imageForService(project *types.Project, imageID string) (plan.Image, bool) {
	if project == nil || imageID == "" {
		return plan.Image{}, false
	}
	for _, img := range project.Assets.Images {
		if img.ID == imageID {
			return img, true
		}
	}
	return plan.Image{}, false
}

func scalingEditChanged(opts *ServiceEditOptions) bool {
	if opts == nil {
		return false
	}
	return opts.ScalingOptions.MinInstances != nil ||
		opts.ScalingOptions.MaxInstances != nil ||
		opts.ScalingOptions.ConcurrencyTarget != nil
}
