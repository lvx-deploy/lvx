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

package planentry

import (
	"lvx-deploy/internal/types"
	"lvx-deploy/internal/types/common"
	"lvx-deploy/internal/types/plan"
)

// ToPlanEntryForAdd converts a newly added component to its plan entry shape,
// including on_deploy: CREATE where the add path sets deploy intent.
func ToPlanEntryForAdd(kind common.ComponentKind, component any) any {
	entry := ToPlanEntry(kind, component)
	return applyDefaultCreateOnDeploy(entry)
}

// ToPlanEntry converts a runtime/plan component to the plan entry type so it
// marshals as it appears in lvx-plan.yaml.
func ToPlanEntry(kind common.ComponentKind, component any) any {
	switch kind {
	case common.ComponentKindModel:
		if m, ok := modelPlanValue(component); ok {
			return m
		}
	case common.ComponentKindImage:
		if img, ok := imagePlanValue(component); ok {
			return img
		}
	case common.ComponentKindService:
		if s, ok := servicePlanValue(component); ok {
			return ServiceFromRuntime(s)
		}
	case common.ComponentKindEndpoint:
		e, ok := endpointComponent(component)
		if !ok {
			return nil
		}
		return EndpointFromRuntime(e)
	case common.ComponentKindKey:
		if k, ok := keyPlanValue(component); ok {
			return KeyFromRuntime(k)
		}
	}
	return nil
}

// FindComponentByKindAndID returns a pointer to the component in the runtime project.
func FindComponentByKindAndID(project types.Project, kind common.ComponentKind, id string) any {
	switch kind {
	case common.ComponentKindModel:
		for i := range project.Assets.Models {
			if project.Assets.Models[i].ID == id {
				return &project.Assets.Models[i]
			}
		}
	case common.ComponentKindImage:
		for i := range project.Assets.Images {
			if project.Assets.Images[i].ID == id {
				return &project.Assets.Images[i]
			}
		}
	case common.ComponentKindService:
		for i := range project.Services {
			if project.Services[i].ID == id {
				return &project.Services[i]
			}
		}
	case common.ComponentKindEndpoint:
		for i := range project.Endpoints {
			if project.Endpoints[i].ID == id {
				return &project.Endpoints[i]
			}
		}
	case common.ComponentKindKey:
		for i := range project.Keys {
			if project.Keys[i].ID == id {
				return &project.Keys[i]
			}
		}
	}
	return nil
}

// ServiceFromRuntime projects a merged service to its lvx-plan.yaml entry shape.
func ServiceFromRuntime(s types.Service) plan.Service {
	scaling := s.Plan.Scaling
	scaling.ConcurrencyTarget = scaling.EffectiveConcurrencyTarget()
	return plan.Service{
		Component: plan.Component{
			Name:     s.Plan.Name,
			ID:       s.ID,
			OnDeploy: s.OnDeploy,
			Desc:     s.Plan.Desc,
			Meta:     s.Meta,
		},
		ImageID:            s.Plan.ImageID,
		InstanceType:       s.Plan.InstanceType,
		TensorParallelSize: plan.EffectiveTensorParallelSize(s.Plan.TensorParallelSize),
		Scaling:            scaling,
		Logging:            plan.EffectiveServiceLogging(s.Plan.Logging),
	}
}

// EndpointFromRuntime projects a merged endpoint to its lvx-plan.yaml entry shape.
func EndpointFromRuntime(e types.Endpoint) plan.Endpoint {
	return plan.Endpoint{
		Component: plan.Component{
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
	}
}

// KeyFromRuntime projects a merged key to its lvx-plan.yaml entry shape.
func KeyFromRuntime(k types.Key) plan.Key {
	return plan.Key{
		Component: plan.Component{
			Name:     k.Plan.Name,
			ID:       k.ID,
			OnDeploy: k.OnDeploy,
			Desc:     k.Plan.Desc,
			Meta:     k.Meta,
		},
		EndpointID:      k.Plan.EndpointID,
		RateLimitPerMin: k.Plan.RateLimitPerMin,
	}
}

func applyDefaultCreateOnDeploy(entry any) any {
	switch e := entry.(type) {
	case plan.Model:
		if e.OnDeploy == "" {
			e.OnDeploy = common.ActionCreate
		}
		return e
	case plan.Image:
		if e.OnDeploy == "" {
			e.OnDeploy = common.ActionCreate
		}
		return e
	case plan.Service:
		if e.OnDeploy == "" {
			e.OnDeploy = common.ActionCreate
		}
		return e
	case plan.Endpoint:
		if e.OnDeploy == "" {
			e.OnDeploy = common.ActionCreate
		}
		return e
	case plan.Key:
		if e.OnDeploy == "" {
			e.OnDeploy = common.ActionCreate
		}
		return e
	default:
		return entry
	}
}

func modelPlanValue(component any) (plan.Model, bool) {
	switch v := component.(type) {
	case plan.Model:
		return v, true
	case *plan.Model:
		if v == nil {
			return plan.Model{}, false
		}
		return *v, true
	default:
		return plan.Model{}, false
	}
}

func imagePlanValue(component any) (plan.Image, bool) {
	switch v := component.(type) {
	case plan.Image:
		return v, true
	case *plan.Image:
		if v == nil {
			return plan.Image{}, false
		}
		return *v, true
	default:
		return plan.Image{}, false
	}
}

func servicePlanValue(component any) (types.Service, bool) {
	switch v := component.(type) {
	case types.Service:
		return v, true
	case *types.Service:
		if v == nil {
			return types.Service{}, false
		}
		return *v, true
	default:
		return types.Service{}, false
	}
}

func keyPlanValue(component any) (types.Key, bool) {
	switch v := component.(type) {
	case types.Key:
		return v, true
	case *types.Key:
		if v == nil {
			return types.Key{}, false
		}
		return *v, true
	default:
		return types.Key{}, false
	}
}

func endpointComponent(component any) (types.Endpoint, bool) {
	switch v := component.(type) {
	case types.Endpoint:
		return v, true
	case *types.Endpoint:
		if v == nil {
			return types.Endpoint{}, false
		}
		return *v, true
	default:
		return types.Endpoint{}, false
	}
}
