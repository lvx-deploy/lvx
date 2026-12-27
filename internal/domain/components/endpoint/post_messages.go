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

package endpoint

import (
	"context"
	"strings"

	"lvx-deploy/internal/clioutput"
	"lvx-deploy/internal/flags"
	"lvx-deploy/internal/types"
	"lvx-deploy/internal/types/common"
)

// AddPostMessages returns user-facing hints after a successful endpoint add.
func (h *Handler) AddPostMessages(_ context.Context, _ *types.Project, endpoint types.Endpoint, opts *EndpointAddOptions) []clioutput.Message {
	return endpointPostMessages(endpoint, opts != nil && opts.WithKey.Enabled())
}

// EditPostMessages returns user-facing hints after a successful endpoint edit.
func (h *Handler) EditPostMessages(project *types.Project, endpoint types.Endpoint, opts *EndpointEditOptions) []clioutput.Message {
	msgs := endpointPostMessages(endpoint, projectHasEndpointKey(project, endpoint.ID))
	if opts != nil && opts.ServiceSet {
		msgs = append(msgs, clioutput.DefaultMessageRegistry.Get(clioutput.InfoEndpointServiceRetargetHint, endpoint.DisplayName()))
	}
	return msgs
}

func projectHasEndpointKey(project *types.Project, endpointID string) bool {
	if project == nil || endpointID == "" {
		return false
	}
	for _, key := range project.Keys {
		if key.Plan.EndpointID == endpointID && key.OnDeploy != common.ActionDelete {
			return true
		}
	}
	return false
}

func endpointPostMessages(endpoint types.Endpoint, hasKey bool) []clioutput.Message {
	var msgs []clioutput.Message
	ref := endpoint.DisplayName()

	hostname := strings.TrimSpace(endpoint.Plan.Hostname)
	if hostname == "" {
		msgs = append(msgs, clioutput.DefaultMessageRegistry.Get(clioutput.WarnEndpointNoHostname, ref, flags.EndpointHostname))
	} else {
		msgs = append(msgs, clioutput.DefaultMessageRegistry.Get(clioutput.InfoEndpointCustomHostnameHint, ref, hostname))
	}

	if endpoint.RequiresAuth() {
		if !hasKey {
			msgs = append(msgs, clioutput.DefaultMessageRegistry.Get(clioutput.InfoEndpointAuthRequiredHint, ref, ref))
		}
	} else {
		msgs = append(msgs, clioutput.DefaultMessageRegistry.Get(
			clioutput.InfoEndpointPublicHint,
			ref,
			flags.EndpointRequireAuth,
			flags.EndpointWithKey,
		))
	}

	return msgs
}
