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

package repository

import (
	"lvx-deploy/internal/servicebind"
	"lvx-deploy/internal/types"
	plantypes "lvx-deploy/internal/types/plan"
	"lvx-deploy/internal/types/state"
)

// MergeProjects combines a PlanProject and a StateProject into a runtime
// types.Project used by the orchestrator, planner, and deploy layer.
//
// Merge rules:
//   - Project-level identity and plan (ID, Name, Provider) come from plan.
//   - Per-component: plan config + on_deploy come from plan; State comes from state.
//   - Components present in state but absent from plan are ignored (no synthetic delete).
func MergeProjects(plan plantypes.Project, stateProj state.Project) (types.Project, error) {
	credentials := plan.Credentials
	p := types.Project{
		ID:            plan.ID,
		OnDeploy:      plan.OnDeploy,
		Name:          plan.Name,
		Desc:          plan.Desc,
		Provider:      plan.Provider,
		Credentials:   credentials,
		StateProvider: stateProj.Provider,
		Assets: types.ProjectAssets{
			Models:      plan.Models,
			Images:      plan.Images,
			StateModels: append([]state.Model(nil), stateProj.Models...),
			StateImages: append([]state.Image(nil), stateProj.Images...),
		},
		Meta: plan.Meta,
	}

	stateServiceMap := make(map[string]state.Service, len(stateProj.Services))
	for _, ss := range stateProj.Services {
		stateServiceMap[ss.ID] = ss
	}
	stateEndpointMap := make(map[string]state.Endpoint, len(stateProj.Endpoints))
	for _, se := range stateProj.Endpoints {
		stateEndpointMap[se.ID] = se
	}
	stateKeyMap := make(map[string]state.Key, len(stateProj.Keys))
	for _, sk := range stateProj.Keys {
		stateKeyMap[sk.ID] = sk
	}

	p.Network = mergeNetwork(plan.Network, stateProj.Network)

	for _, ps := range plan.Services {
		s := types.Service{
			ID:       ps.ID,
			OnDeploy: ps.OnDeploy,
			Plan: types.ServiceConfig{
				Name:               ps.Name,
				Desc:               ps.Desc,
				ImageID:            ps.ImageID,
				InstanceType:       ps.InstanceType,
				GPU:                ps.GPU,
				Architecture:       ps.Architecture,
				Accelerator:        ps.Accelerator,
				TensorParallelSize: plantypes.EffectiveTensorParallelSize(ps.TensorParallelSize),
				Scaling:            ps.Scaling,
				Logging:            plantypes.EffectiveServiceLogging(ps.Logging),
			},
			Meta: ps.Meta,
		}
		if ss, ok := stateServiceMap[ps.ID]; ok {
			s.State = serviceStateFromStateService(ss)
		}
		s, err := servicebind.BindServiceAssets(s, p.Assets)
		if err != nil {
			return types.Project{}, err
		}
		p.Services = append(p.Services, s)
	}

	for _, pe := range plan.Endpoints {
		e := types.Endpoint{
			OnDeploy: pe.OnDeploy,
			ID:       pe.ID,
			Plan: types.EndpointConfig{
				Name:                  pe.Name,
				Desc:                  pe.Desc,
				ServiceID:             pe.ServiceID,
				Hostname:              pe.Hostname,
				PathPrefix:            pe.PathPrefix,
				RequireAuth:           pe.RequireAuth,
				PublicRateLimitPerMin: pe.PublicRateLimitPerMin,
			},
			Meta: pe.Meta,
		}
		if se, ok := stateEndpointMap[pe.ID]; ok {
			e.State = se
		}
		p.Endpoints = append(p.Endpoints, e)
	}

	for _, pk := range plan.Keys {
		k := types.Key{
			OnDeploy: pk.OnDeploy,
			ID:       pk.ID,
			Plan: types.KeyConfig{
				Name:            pk.Name,
				Desc:            pk.Desc,
				EndpointID:      pk.EndpointID,
				RateLimitPerMin: pk.RateLimitPerMin,
			},
			Meta: pk.Meta,
		}
		if sk, ok := stateKeyMap[pk.ID]; ok {
			k.State = sk
		}
		p.Keys = append(p.Keys, k)
	}

	return p, nil
}

// StateProjectFromProject converts a runtime types.Project to a StateProject
// suitable for writing to lvx-state.yaml. Used by the orchestrator to persist
// deploy results after operating on the merged types.Project.
func StateProjectFromProject(p types.Project) state.Project {
	sp := state.Project{
		ID:       p.ID,
		Name:     p.Name,
		Desc:     p.Desc,
		Provider: p.StateProvider,
		Models:   p.Assets.StateModels,
		Images:   p.Assets.StateImages,
		Meta:     p.Meta,
	}

	sp.Network = networkToStateNetwork(p.Network)

	for _, s := range p.Services {
		sp.Services = append(sp.Services, stateServiceFromService(s))
	}

	for _, e := range p.Endpoints {
		sp.Endpoints = append(sp.Endpoints, e.State)
	}

	for _, k := range p.Keys {
		sp.Keys = append(sp.Keys, k.State)
	}

	return sp
}

// PlanFromRuntime converts a runtime types.Project to a PlanProject
// suitable for writing to lvx-plan.yaml. Used by command-layer code (add/edit/delete)
// after modifying the merged types.Project to persist plan changes.
func PlanFromRuntime(p types.Project) plantypes.Project {
	pp := plantypes.Project{
		ID:          p.ID,
		OnDeploy:    p.OnDeploy,
		Name:        p.Name,
		Desc:        p.Desc,
		Provider:    p.Provider,
		Credentials: p.Credentials,
		Models:      p.Assets.Models,
		Images:      p.Assets.Images,
		Meta:        p.Meta,
	}

	pp.Network = NetworkToPlanNetwork(p.Network)

	for _, s := range p.Services {
		pp.Services = append(pp.Services, plantypes.Service{
			Component: plantypes.Component{
				Name:     s.Plan.Name,
				ID:       s.ID,
				OnDeploy: s.OnDeploy,
				Desc:     s.Plan.Desc,
				Meta:     s.Meta,
			},
			ImageID:            s.Plan.ImageID,
			InstanceType:       s.Plan.InstanceType,
			GPU:                s.Plan.GPU,
			Architecture:       s.Plan.Architecture,
			Accelerator:        s.Plan.Accelerator,
			TensorParallelSize: plantypes.EffectiveTensorParallelSize(s.Plan.TensorParallelSize),
			Scaling:            s.Plan.Scaling,
			Logging:            plantypes.EffectiveServiceLogging(s.Plan.Logging),
		})
	}

	for _, e := range p.Endpoints {
		pp.Endpoints = append(pp.Endpoints, plantypes.Endpoint{
			Component: plantypes.Component{
				Name:     e.Plan.Name,
				ID:       e.ID,
				OnDeploy: e.OnDeploy,
				Desc:     e.Plan.Desc,
				Meta:     e.Meta,
			},
			ServiceID:             e.Plan.ServiceID,
			Hostname:              e.Plan.Hostname,
			PathPrefix:            e.Plan.PathPrefix,
			RequireAuth:           e.Plan.RequireAuth,
			PublicRateLimitPerMin: e.Plan.PublicRateLimitPerMin,
		})
	}

	for _, k := range p.Keys {
		pp.Keys = append(pp.Keys, plantypes.Key{
			Component: plantypes.Component{
				Name:     k.Plan.Name,
				ID:       k.ID,
				OnDeploy: k.OnDeploy,
				Desc:     k.Plan.Desc,
				Meta:     k.Meta,
			},
			EndpointID:      k.Plan.EndpointID,
			RateLimitPerMin: k.Plan.RateLimitPerMin,
		})
	}

	return pp
}

// RuntimeFromState converts a StateProject to a runtime types.Project.
// Used by the orchestrator to reconstruct the pre-deployment state baseline.
func RuntimeFromState(sp state.Project) types.Project {
	p := types.Project{
		Name:          sp.Name,
		ID:            sp.ID,
		Desc:          sp.Desc,
		StateProvider: sp.Provider,
		Meta:          sp.Meta,
	}
	if sp.Network.Deployed() {
		net := stateNetworkToNetwork(sp.Network)
		p.Network = &net
	}
	for _, ss := range sp.Services {
		p.Services = append(p.Services, ServiceFromState(ss))
	}
	for _, se := range sp.Endpoints {
		p.Endpoints = append(p.Endpoints, types.Endpoint{
			ID:    se.ID,
			State: se,
			Meta:  se.Meta,
		})
	}
	for _, sk := range sp.Keys {
		p.Keys = append(p.Keys, types.Key{
			ID:    sk.ID,
			State: sk,
			Meta:  sk.Meta,
		})
	}
	p.Assets = types.ProjectAssets{
		StateModels: sp.Models,
		StateImages: sp.Images,
	}
	return p
}

// ServiceFromState projects a state-only service for runtime operations.
func ServiceFromState(ss state.Service) types.Service {
	return types.Service{ID: ss.ID, Plan: types.ServiceConfig{Name: ss.Name}, State: serviceStateFromStateService(ss), Meta: ss.Meta}
}

// StateFromService projects one runtime service to its serialized state.
func StateFromService(service types.Service) state.Service {
	return stateServiceFromService(service)
}

// serviceStateFromStateService translates the flat StateService to the runtime
// ServiceState used by the orchestrator.
func serviceStateFromStateService(ss state.Service) types.ServiceState {
	state := types.ServiceState{
		Status: ss.Status,
	}
	if ss.AWS != nil {
		state.DeployJournal = ss.AWS.DeployJournal
		state.ReconciledScaling = ss.AWS.ReconciledScaling
		state.ReconciledLogging = ss.AWS.ReconciledLogging
		state.ReconciledAuthManifest = ss.AWS.ReconciledAuthManifest
	}
	return state
}

// stateServiceFromService translates a runtime Service back to StateService.
func stateServiceFromService(s types.Service) state.Service {
	ss := state.Service{
		Component: state.Component{
			Name: s.Plan.Name,
			ID:   s.ID,
			Meta: s.Meta,
		},
		Status: s.State.Status,
	}
	if s.State.DeployJournal != nil || s.State.ReconciledScaling != nil || s.State.ReconciledLogging != nil || s.State.ReconciledAuthManifest != nil {
		ss.AWS = &state.ServiceAWS{
			DeployJournal:          s.State.DeployJournal,
			ReconciledScaling:      s.State.ReconciledScaling,
			ReconciledLogging:      s.State.ReconciledLogging,
			ReconciledAuthManifest: s.State.ReconciledAuthManifest,
		}
	}
	return ss
}
