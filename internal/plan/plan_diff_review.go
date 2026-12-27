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
	"strings"

	"lvx-deploy/internal/planner"
	"lvx-deploy/internal/planpreview"
	"lvx-deploy/internal/types/common"
	plantypes "lvx-deploy/internal/types/plan"
)

type planDiffNetworkFoundationYAML struct {
	Foundation plantypes.NetworkFoundation `yaml:"foundation"`
}

type planDiffNetworkEdgeYAML struct {
	Edge plantypes.NetworkEdge `yaml:"edge"`
}

type planDiffModelYAML struct {
	Name string `yaml:"name,omitempty"`
	ID   string `yaml:"id,omitempty"`
	Ref  string `yaml:"ref,omitempty"`
}

type planDiffImageResolvedYAML struct {
	BundleName      string `yaml:"bundle_name,omitempty"`
	TextServingOnly bool   `yaml:"text_serving_only,omitempty"`
	ReasoningParser string `yaml:"reasoning_parser,omitempty"`
}

type planDiffImageYAML struct {
	Name         string                     `yaml:"name,omitempty"`
	ID           string                     `yaml:"id,omitempty"`
	ModelID      string                     `yaml:"model_id,omitempty"`
	InstanceType string                     `yaml:"instance_type,omitempty"`
	RuntimeArgs  map[string]string          `yaml:"runtime_args,omitempty"`
	Architecture string                     `yaml:"architecture,omitempty"`
	Resolved     *planDiffImageResolvedYAML `yaml:"resolved,omitempty"`
}

type planDiffServiceYAML struct {
	Name               string                    `yaml:"name,omitempty"`
	ID                 string                    `yaml:"id,omitempty"`
	ImageID            string                    `yaml:"image_id,omitempty"`
	InstanceType       string                    `yaml:"instance_type,omitempty"`
	TensorParallelSize int                       `yaml:"tensor_parallel_size,omitempty"`
	Scaling            plantypes.ServiceScaling  `yaml:"scaling"`
	Logging            *plantypes.ServiceLogging `yaml:"logging,omitempty"`
}

type planDiffEndpointYAML struct {
	Name                  string `yaml:"name,omitempty"`
	ID                    string `yaml:"id,omitempty"`
	ServiceID             string `yaml:"service_id,omitempty"`
	Hostname              string `yaml:"hostname"`
	PathPrefix            string `yaml:"path_prefix,omitempty"`
	RequireAuth           *bool  `yaml:"require_auth,omitempty"`
	PublicRateLimitPerMin int    `yaml:"public_rate_limit_per_min,omitempty"`
}

type planDiffKeyYAML struct {
	Name            string `yaml:"name,omitempty"`
	ID              string `yaml:"id,omitempty"`
	EndpointID      string `yaml:"endpoint_id,omitempty"`
	RateLimitPerMin int    `yaml:"rate_limit_per_min,omitempty"`
}

type planDiffCredentialsYAML struct {
	DockerHub   *planDiffDockerHubCredentialsYAML   `yaml:"docker_hub,omitempty"`
	HuggingFace *planDiffHuggingFaceCredentialsYAML `yaml:"hugging_face,omitempty"`
}

type planDiffDockerHubCredentialsYAML struct {
	OnDeploy common.Action `yaml:"on_deploy,omitempty"`
	Username string        `yaml:"username,omitempty"`
}

type planDiffHuggingFaceCredentialsYAML struct {
	OnDeploy common.Action `yaml:"on_deploy,omitempty"`
	Enabled  bool          `yaml:"enabled,omitempty"`
}

type planDiffProjectShellYAML struct {
	Name string `yaml:"name,omitempty"`
	ID   string `yaml:"id"`
}

func projectEntryForPlanDiff(op planner.Operation, entry any) any {
	if entry == nil {
		return nil
	}
	switch op.ComponentType {
	case common.ComponentKindModel:
		return projectModelForPlanDiff(entry)
	case common.ComponentKindImage:
		return projectImageForPlanDiff(entry)
	case common.ComponentKindService:
		return projectServiceForPlanDiff(entry)
	case common.ComponentKindEndpoint:
		return projectEndpointForPlanDiff(entry)
	case common.ComponentKindKey:
		return projectKeyForPlanDiff(entry)
	case common.ComponentKindNetwork:
		return projectNetworkForPlanDiff(op, entry)
	case common.ComponentKindCredentials:
		return projectCredentialsForPlanDiff(op, entry)
	case common.ComponentKindProject:
		return projectShellForPlanDiff(entry)
	default:
		return entry
	}
}

func projectShellForPlanDiff(entry any) any {
	switch v := entry.(type) {
	case planpreview.ProjectShellEntry:
		return planDiffProjectShellYAML{
			Name: strings.TrimSpace(v.Name),
			ID:   strings.TrimSpace(v.ID),
		}
	default:
		return entry
	}
}

func networkFoundationFromPlanDiffEntry(entry any) (plantypes.NetworkFoundation, bool) {
	switch v := entry.(type) {
	case plantypes.Network:
		return v.Foundation, true
	case planpreview.NetworkPlanSnippet:
		return v.Network.Foundation, true
	case planpreview.NetworkFoundationPlanSnippet:
		return v.Network.Foundation, true
	default:
		return plantypes.NetworkFoundation{}, false
	}
}

func dockerHubFromPlanDiffEntry(entry any) (plantypes.DockerHubCredentials, bool) {
	switch v := entry.(type) {
	case plantypes.DockerHubCredentials:
		return v, true
	case planpreview.CredentialsDockerHubPlanSnippet:
		return v.Credentials.DockerHub, true
	case planpreview.CredentialsPlanSnippet:
		return v.Credentials.DockerHub, true
	case plantypes.Credentials:
		return v.DockerHub, true
	default:
		return plantypes.DockerHubCredentials{}, false
	}
}

func projectModelForPlanDiff(entry any) any {
	m, ok := entry.(plantypes.Model)
	if !ok {
		return entry
	}
	return planDiffModelYAML{
		Name: strings.TrimSpace(m.Name),
		ID:   strings.TrimSpace(m.ID),
		Ref:  strings.TrimSpace(m.Ref),
	}
}

func projectImageForPlanDiff(entry any) any {
	img, ok := entry.(plantypes.Image)
	if !ok {
		return entry
	}
	out := planDiffImageYAML{
		Name:         strings.TrimSpace(img.Name),
		ID:           strings.TrimSpace(img.ID),
		ModelID:      strings.TrimSpace(img.ModelID),
		InstanceType: strings.TrimSpace(img.InstanceType),
		RuntimeArgs:  img.Inference.RuntimeArgs,
	}
	if img.Resolved != nil {
		out.Architecture = strings.TrimSpace(img.Resolved.Architecture)
	}
	if resolved := imageResolvedForPlanDiff(img.Resolved); resolved != nil {
		out.Resolved = resolved
	}
	return out
}

func imageResolvedForPlanDiff(res *plantypes.ImageResolution) *planDiffImageResolvedYAML {
	if res == nil {
		return nil
	}
	bn := strings.TrimSpace(res.BundleName)
	if bn == "" {
		return nil
	}
	return &planDiffImageResolvedYAML{BundleName: bn, TextServingOnly: res.TextOnly, ReasoningParser: res.ReasoningParser}
}

func projectServiceForPlanDiff(entry any) any {
	s, ok := entry.(plantypes.Service)
	if !ok {
		return entry
	}
	out := planDiffServiceYAML{
		Name:               strings.TrimSpace(s.Name),
		ID:                 strings.TrimSpace(s.ID),
		ImageID:            strings.TrimSpace(s.ImageID),
		InstanceType:       strings.TrimSpace(s.InstanceType),
		TensorParallelSize: plantypes.EffectiveTensorParallelSize(s.TensorParallelSize),
		Scaling:            s.Scaling,
	}
	logging := plantypes.EffectiveServiceLogging(s.Logging)
	out.Logging = &logging
	return out
}

func projectEndpointForPlanDiff(entry any) any {
	e, ok := entry.(plantypes.Endpoint)
	if !ok {
		return entry
	}
	out := planDiffEndpointYAML{
		Name:       strings.TrimSpace(e.Name),
		ID:         strings.TrimSpace(e.ID),
		ServiceID:  strings.TrimSpace(e.ServiceID),
		Hostname:   e.Hostname,
		PathPrefix: strings.TrimSpace(e.PathPrefix),
	}
	if !e.RequiresAuth() {
		out.RequireAuth = new(false)
	}
	if e.PublicRateLimitPerMin > 0 {
		out.PublicRateLimitPerMin = e.PublicRateLimitPerMin
	}
	return out
}

func projectKeyForPlanDiff(entry any) any {
	k, ok := entry.(plantypes.Key)
	if !ok {
		return entry
	}
	out := planDiffKeyYAML{
		Name:       strings.TrimSpace(k.Name),
		ID:         strings.TrimSpace(k.ID),
		EndpointID: strings.TrimSpace(k.EndpointID),
	}
	if k.RateLimitPerMin > 0 {
		out.RateLimitPerMin = k.RateLimitPerMin
	}
	return out
}

func projectNetworkForPlanDiff(op planner.Operation, entry any) any {
	switch op.ComponentID {
	case planner.NetworkFoundationComponentID, planner.NetworkFoundationRepairComponentID:
		f, ok := networkFoundationFromPlanDiffEntry(entry)
		if !ok {
			return entry
		}
		f.OnDeploy = ""
		return planDiffNetworkFoundationYAML{Foundation: f}
	case planner.NetworkEdgeComponentID:
		n, ok := entry.(plantypes.Network)
		if !ok {
			return entry
		}
		edge := plantypes.NormalizeNetworkEdge(n.Edge)
		edge.OnDeploy = ""
		return planDiffNetworkEdgeYAML{Edge: edge}
	default:
		return entry
	}
}

func projectCredentialsForPlanDiff(op planner.Operation, entry any) any {
	switch op.ComponentID {
	case planner.DockerHubCredentialsComponentID:
		if _, ok := entry.(planpreview.CredentialsPlanSnippet); ok {
			return entry
		}
		c, ok := dockerHubFromPlanDiffEntry(entry)
		if !ok {
			return entry
		}
		if !c.Configured() {
			return planDiffCredentialsYAML{}
		}
		dockerHub := &planDiffDockerHubCredentialsYAML{Username: strings.TrimSpace(c.Username)}
		if c.OnDeploy == common.ActionUpdate {
			dockerHub.OnDeploy = c.OnDeploy
		}
		return planDiffCredentialsYAML{DockerHub: dockerHub}
	case planner.HuggingFaceCredentialsComponentID:
		c, ok := entry.(plantypes.HuggingFaceCredentials)
		if !ok {
			return entry
		}
		if !c.Configured() {
			return planDiffCredentialsYAML{}
		}
		huggingFace := &planDiffHuggingFaceCredentialsYAML{Enabled: c.Enabled}
		if c.OnDeploy == common.ActionUpdate {
			huggingFace.OnDeploy = c.OnDeploy
		}
		return planDiffCredentialsYAML{HuggingFace: huggingFace}
	default:
		return entry
	}
}
