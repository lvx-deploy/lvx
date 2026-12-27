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

// Package deploypolicy assesses local deploy eligibility without I/O or rendering.
package deploypolicy

import (
	"strings"

	"lvx-deploy/internal/credentials"
	"lvx-deploy/internal/ec2quota"
	"lvx-deploy/internal/planner"
	"lvx-deploy/internal/projectstatus"
	"lvx-deploy/internal/servicescaling"
	"lvx-deploy/internal/types"
	"lvx-deploy/internal/types/common"
	"lvx-deploy/internal/types/state"
)

type Code string

const (
	EdgeMissing              Code = "network.edge.missing"
	EdgeNotReady             Code = "network.edge.not_ready"
	FoundationMissing        Code = "network.foundation.missing"
	FoundationDeleting       Code = "network.foundation.deleting"
	ProjectInFlight          Code = "project.delete.in_flight"
	ProjectForwardSuppressed Code = "project.delete.forward_suppressed"
	QuotaShortfall           Code = "quota.shortfall"
	DockerHubUsernameMissing Code = "credentials.dockerhub.username_missing"
	DockerHubTokenMissing    Code = "credentials.dockerhub.token_missing"
	HuggingFaceTokenMissing  Code = "credentials.huggingface.token_missing"
)

type Reference struct {
	Kind common.ComponentKind
	ID   string
}
type Issue struct {
	Code                                Code
	Components                          []Reference
	Services, Endpoints, Models, Images bool
	InFlight                            []projectstatus.DeleteBlocker
	Quota                               ec2quota.FamilyResult
}
type Assessment struct{ Blockers, Warnings []Issue }

// Assess consumes snapshots and already fetched quota facts. Inference support
// remains owned by inferencepolicy. Blocker precedence preserves the CLI contract.
func Assess(diff *planner.DiffResult, quotas []ec2quota.FamilyResult, available ...credentials.AvailableTokens) Assessment {
	var result Assessment
	var tokens credentials.AvailableTokens
	if len(available) > 0 {
		tokens = available[0]
	}
	result.Warnings = credentialIssues(diff, tokens)
	block := func(issue Issue) {
		result.Blockers = append(result.Blockers, issue)
		result.Warnings = append(result.Warnings, issue)
	}
	if diff != nil {
		if diff.Plan != nil && diff.Plan.Network != nil {
			net := diff.Plan.Network
			var services, endpoints bool
			var refs []Reference
			for _, svc := range diff.Services.ToCreate {
				services = true
				refs = append(refs, Reference{common.ComponentKindService, svc.ID})
			}
			for _, svc := range diff.Services.ToUpdate {
				if servicescaling.DeployNeedsNetworkEdge(svc.OnDeploy, svc.State.Status, svc.State.ReconciledScaling, svc.Plan.Scaling) {
					services = true
					refs = append(refs, Reference{common.ComponentKindService, svc.ID})
				}
			}
			for _, group := range [][]types.Endpoint{diff.Endpoints.ToCreate, diff.Endpoints.ToUpdate, diff.Endpoints.ToRewire} {
				for _, ept := range group {
					endpoints = true
					refs = append(refs, Reference{common.ComponentKindEndpoint, ept.ID})
				}
			}
			if services || endpoints {
				issue := Issue{Services: services, Endpoints: endpoints, Components: refs}
				if !net.Plan.EdgeDesired() {
					issue.Code = EdgeMissing
					block(issue)
				} else if diff.Network.ToCreateEdge == nil {
					var observed *types.Network
					if diff.State != nil {
						observed = diff.State.Network
					}
					if !types.NetworkEdgeComplete(observed) {
						issue.Code = EdgeNotReady
						block(issue)
					}
				}
			}
		}
		staging, images := NeedsModelStaging(diff), len(diff.Images.ToBuild) > 0
		if !diff.Project.DeletePending && (staging || images) {
			issue := Issue{Models: staging, Images: images}
			for _, m := range diff.Models.ToStage {
				issue.Components = append(issue.Components, Reference{common.ComponentKindModel, m.ID})
			}
			for _, img := range diff.Images.ToBuild {
				issue.Components = append(issue.Components, Reference{common.ComponentKindImage, img.ID})
			}
			var net *types.Network
			if diff.Plan != nil {
				net = diff.Plan.Network
			}
			if net != nil && net.Plan.Foundation.OnDeploy == common.ActionDelete {
				issue.Code = FoundationDeleting
				block(issue)
			} else if net == nil || !net.Plan.FoundationDesired() {
				issue.Code = FoundationMissing
				block(issue)
			}
		}
		if diff.Project.DeletePending {
			var observed state.Project
			if diff.State != nil {
				observed = state.Project{ID: diff.State.ID, Provider: diff.State.StateProvider, Models: diff.State.Assets.StateModels, Images: diff.State.Assets.StateImages}
			}
			var active []projectstatus.DeleteBlocker
			if diff.Plan != nil {
				active = projectstatus.DeleteBlockers(*diff.Plan, observed)
			}
			if len(active) > 0 {
				block(Issue{Code: ProjectInFlight, InFlight: active, Components: []Reference{{common.ComponentKindProject, diff.Plan.ID}}})
			}
			if diff.Project.SuppressedForwardWork {
				result.Warnings = append(result.Warnings, Issue{Code: ProjectForwardSuppressed})
			}
		}
	}
	for _, quota := range quotas {
		if quota.Short {
			block(Issue{Code: QuotaShortfall, Quota: quota})
		}
	}
	return result
}
func NeedsModelStaging(diff *planner.DiffResult) bool {
	return diff != nil && (len(diff.Models.ToStage) > 0 || diff.Models.NeedsWorkerCreate)
}

func credentialIssues(diff *planner.DiffResult, tokens credentials.AvailableTokens) []Issue {
	if diff == nil || diff.Plan == nil {
		return nil
	}
	needsToken := func(a common.Action) bool { return a == common.ActionCreate || a == common.ActionUpdate }
	var hubARN, hfARN string
	if diff.State != nil && diff.State.StateProvider.AWS != nil {
		hubARN = diff.State.StateProvider.AWS.Secrets.DockerHub.CredentialsSecretARN
		hfARN = diff.State.StateProvider.AWS.Secrets.HuggingFace.CredentialsSecretARN
	}
	var issues []Issue
	if (len(diff.Images.ToBuild) > 0 || needsToken(diff.Credentials.DockerHubSecret)) && strings.TrimSpace(hubARN) == "" {
		if strings.TrimSpace(diff.Plan.Credentials.DockerHub.Username) == "" {
			issues = append(issues, Issue{Code: DockerHubUsernameMissing})
		} else if !tokens.DockerHub {
			issues = append(issues, Issue{Code: DockerHubTokenMissing})
		}
	}
	if ((diff.Plan.Credentials.HuggingFace.Configured() && NeedsModelStaging(diff)) || needsToken(diff.Credentials.HuggingFaceSecret)) && strings.TrimSpace(hfARN) == "" && !tokens.HuggingFace {
		issues = append(issues, Issue{Code: HuggingFaceTokenMissing})
	}
	return issues
}
