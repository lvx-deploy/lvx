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

package plan

import (
	"lvx-deploy/internal/planner"
	"lvx-deploy/internal/planpreview"
	"lvx-deploy/internal/types/common"
	plantypes "lvx-deploy/internal/types/plan"
)

func entryDiffForCredentials(op planner.Operation, ctx EntryDiffContext) (before, after any, ok bool) {
	if ctx.Diff == nil || ctx.Diff.Plan == nil {
		return nil, nil, false
	}
	creds := ctx.Diff.Plan.Credentials
	switch op.ComponentID {
	case planner.DockerHubCredentialsComponentID:
		return entryDiffForDockerHub(op.Action, creds)
	case planner.HuggingFaceCredentialsComponentID:
		return entryDiffForHuggingFace(op.Action, creds)
	default:
		return nil, nil, false
	}
}

func entryDiffForDockerHub(action common.Action, creds plantypes.Credentials) (before, after any, ok bool) {
	current := creds.DockerHub
	switch action {
	case common.ActionCreate:
		if !current.Configured() {
			return nil, nil, false
		}
		return nil, current, true
	case common.ActionDelete:
		return credentialsEntryDeleteDiff(creds, func(c *plantypes.Credentials) {
			c.DockerHub = plantypes.EmptyDockerHubCredentials()
		})
	case common.ActionUpdate:
		// Username is unchanged. on_deploy is the plan signal that deploy will
		// rewrite the Secrets Manager token, so the after side keeps it.
		before := current
		before.OnDeploy = ""
		return before, current, true
	default:
		return nil, nil, false
	}
}

func entryDiffForHuggingFace(action common.Action, creds plantypes.Credentials) (before, after any, ok bool) {
	current := creds.HuggingFace
	switch action {
	case common.ActionCreate:
		return nil, current, true
	case common.ActionDelete:
		// HF delete is often on_deploy-only; use a stable before/after pair so durable
		// plan diff still shows hugging_face cleared (see format_plan_diff_huggingface_delete golden).
		before := planpreview.CredentialsEntry(plantypes.Credentials{
			DockerHub:   creds.DockerHub,
			HuggingFace: plantypes.HuggingFaceCredentials{OnDeploy: common.ActionCreate, Enabled: true},
		})
		afterCreds := creds
		afterCreds.HuggingFace = plantypes.EmptyHuggingFaceCredentials()
		afterCreds.HuggingFace.OnDeploy = ""
		afterCreds.DockerHub.OnDeploy = ""
		return before, planpreview.CredentialsEntry(afterCreds), true
	case common.ActionUpdate:
		before := current
		before.OnDeploy = ""
		return before, current, true
	default:
		return nil, nil, false
	}
}

// credentialsEntryDeleteDiff returns durable before/after credentials blocks for delete
// operations, preserving sibling credential slots from the plan.
func credentialsEntryDeleteDiff(creds plantypes.Credentials, clear func(*plantypes.Credentials)) (before, after any, ok bool) {
	beforeCreds := creds
	beforeCreds.DockerHub.OnDeploy = ""
	beforeCreds.HuggingFace.OnDeploy = ""
	afterCreds := creds
	clear(&afterCreds)
	afterCreds.DockerHub.OnDeploy = ""
	afterCreds.HuggingFace.OnDeploy = ""
	return planpreview.CredentialsEntry(beforeCreds), planpreview.CredentialsEntry(afterCreds), true
}
