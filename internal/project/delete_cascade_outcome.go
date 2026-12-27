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

package project

import (
	"strings"

	"lvx-deploy/internal/assets"
	"lvx-deploy/internal/clioutput"
	"lvx-deploy/internal/planentry"
	"lvx-deploy/internal/planpreview"
	"lvx-deploy/internal/repository"
	"lvx-deploy/internal/types"
	"lvx-deploy/internal/types/common"
)

func cascadeProjectShellBefore(project *types.Project) any {
	if project == nil {
		return nil
	}
	planProj := repository.PlanFromRuntime(*project)
	entry := planpreview.ProjectShellEntryFrom(planProj)
	entry.OnDeploy = ""
	return entry
}

func cascadePlanEntryBefore(project *types.Project, c LiveComponent) any {
	if project == nil {
		return nil
	}
	planProj := repository.PlanFromRuntime(*project)
	switch c.Kind {
	case common.ComponentKindNetwork:
		if c.ID == networkFoundationRef {
			f := planProj.Network.Foundation
			f.OnDeploy = ""
			return planpreview.NetworkFoundationSnippet(f)
		}
		if c.ID == networkEdgeRef {
			e := planProj.Network.Edge
			e.OnDeploy = ""
			return planpreview.NetworkEdgeSnippet(e)
		}
	case common.ComponentKindCredentials:
		if c.ID == credentialDockerHubID {
			d := planProj.Credentials.DockerHub
			d.OnDeploy = ""
			return planpreview.CredentialsDockerHubEntry(d)
		}
		if c.ID == credentialHuggingFaceID {
			h := planProj.Credentials.HuggingFace
			h.OnDeploy = ""
			return planpreview.CredentialsHuggingFaceEntry(h)
		}
	case common.ComponentKindProject:
		return cascadeProjectShellBefore(project)
	}
	return cascadePlanEntryAfter(project, CascadePlannedComponent{
		Kind: c.Kind,
		ID:   c.ID,
		Name: c.Name,
	})
}

func cascadePlanEntryAfter(project *types.Project, item CascadePlannedComponent) any {
	if project == nil || item.Removed {
		return nil
	}
	planProj := repository.PlanFromRuntime(*project)
	switch item.Kind {
	case common.ComponentKindNetwork:
		if item.ID == networkFoundationRef {
			return planpreview.NetworkFoundationSnippet(planProj.Network.Foundation)
		}
		if item.ID == networkEdgeRef {
			return planpreview.NetworkEdgeSnippet(planProj.Network.Edge)
		}
		return planpreview.NetworkEntry(planProj.Network)
	case common.ComponentKindCredentials:
		if item.ID == credentialDockerHubID {
			return planpreview.CredentialsDockerHubEntry(planProj.Credentials.DockerHub)
		}
		if item.ID == credentialHuggingFaceID {
			return planpreview.CredentialsHuggingFaceEntry(planProj.Credentials.HuggingFace)
		}
		return planpreview.CredentialsEntry(planProj.Credentials)
	case common.ComponentKindProject:
		return planpreview.ProjectShellEntryFrom(planProj)
	default:
		comp := planentry.FindComponentByKindAndID(*project, item.Kind, item.ID)
		return planentry.ToPlanEntry(item.Kind, comp)
	}
}

func cascadePlannedSuccessMessage(item CascadePlannedComponent) clioutput.Message {
	if item.Kind == common.ComponentKindProject {
		return clioutput.DefaultMessageRegistry.Get(clioutput.OKProjectDeleted, item.Name, item.ID)
	}
	if item.Kind == common.ComponentKindCredentials {
		code := clioutput.OKCredentialDockerHubDeleted
		if item.ID == credentialHuggingFaceID {
			code = clioutput.OKCredentialHuggingFaceDeleted
		}
		return clioutput.DefaultMessageRegistry.Get(code)
	}
	if item.Kind == common.ComponentKindNetwork {
		if item.Removed {
			return clioutput.DefaultMessageRegistry.Get(clioutput.OKNetworkRemoved)
		}
		return clioutput.DefaultMessageRegistry.Get(clioutput.OKNetworkDeleted)
	}

	kind := strings.ToUpper(string(item.Kind))
	code := "OK_" + kind + "_DELETED"
	if item.Removed {
		code = "OK_" + kind + "_REMOVED"
	}
	return clioutput.DefaultMessageRegistry.Get(code, assets.ComponentLabel(item.ID, item.Name))
}

// PresentProjectDeletePlanOutcome prints per-component plan-entry diffs and standard next steps.
func PresentProjectDeletePlanOutcome(p clioutput.Presenter, planned []CascadePlannedComponent, project *types.Project) {
	for _, item := range planned {
		msg := cascadePlannedSuccessMessage(item)
		var after any
		if !item.Removed {
			after = cascadePlanEntryAfter(project, item)
		}
		clioutput.PresentSuccessPlanEntryChange(p, msg, item.BeforeEntry, after)
	}
	clioutput.PresentPlanNextSteps(p)
}
