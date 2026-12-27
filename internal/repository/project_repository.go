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
	"errors"
	"fmt"
	"io/fs"
	"lvx-deploy/internal/defaults"
	"lvx-deploy/internal/id"
	"lvx-deploy/internal/statejournal"
	plantypes "lvx-deploy/internal/types/plan"
	"lvx-deploy/internal/types/state"
)

// ProjectRepository handles reading and writing project files (plan and state)
type ProjectRepository struct {
	planPath  string
	statePath string
}

// New creates a new ProjectRepository with default file paths
func New() *ProjectRepository {
	return &ProjectRepository{
		planPath:  defaults.PlanFileName,
		statePath: defaults.StateFileName,
	}
}

// NewWithPaths creates a ProjectRepository with custom file paths
func NewWithPaths(planPath, statePath string) *ProjectRepository {
	return &ProjectRepository{
		planPath:  planPath,
		statePath: statePath,
	}
}

// GetPlanPath returns the configured plan file path
func (r *ProjectRepository) GetPlanPath() string {
	return r.planPath
}

// GetStatePath returns the configured state file path
func (r *ProjectRepository) GetStatePath() string {
	return r.statePath
}

// PlanExists checks if the plan file exists
func (r *ProjectRepository) PlanExists() bool {
	_, err := r.ReadPlan()
	return err == nil
}

// StateExists checks if the state file exists
func (r *ProjectRepository) StateExists() bool {
	_, err := r.ReadState()
	return err == nil
}

// ==============================================================================
// Typed read/write - operate on PlanProject / StateProject directly.
// ==============================================================================

// ReadPlan reads the plan file into the typed PlanProject.
func (r *ProjectRepository) ReadPlan() (plantypes.Project, error) {
	var project plantypes.Project

	if err := readYAML(r.planPath, &project); err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return plantypes.Project{}, ErrPlanNotFound
		}
		return plantypes.Project{}, fmt.Errorf("reading plan file: %w", err)
	}

	project.Network.Edge = plantypes.NormalizeNetworkEdge(project.Network.Edge)
	if err := plantypes.ValidateWAFChatBodySizePolicy(project.Network.Edge.WAF.ChatBodySizePolicy); err != nil {
		return plantypes.Project{}, fmt.Errorf("invalid plan: %w", err)
	}
	if err := plantypes.ValidateNetworkEdgeWAFRateLimitInPlan(project.Network.Edge.WAF.RateLimitPerFiveMin); err != nil {
		return plantypes.Project{}, fmt.Errorf("invalid plan: %w", err)
	}
	return project, nil
}

// ReadState reads the state file into the typed StateProject and validates
// the project ID.
func (r *ProjectRepository) ReadState() (state.Project, error) {
	var project state.Project

	if err := readYAML(r.statePath, &project); err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return state.Project{}, ErrStateNotFound
		}
		return state.Project{}, fmt.Errorf("reading state file: %w", err)
	}

	// An empty project ID means the state file is a blank/uninitialized template.
	// Treat it the same as absent state so the deploy can bootstrap from the plan.
	if project.ID == "" {
		return state.Project{}, ErrStateNotFound
	}

	if err := id.ValidateProjectID(project.ID); err != nil {
		return state.Project{}, fmt.Errorf("%w: %v", ErrInvalidProjectID, err)
	}

	statejournal.NormalizeProject(&project)

	return project, nil
}

// WritePlan writes a PlanProject to the plan file with appropriate header.
func (r *ProjectRepository) WritePlan(project plantypes.Project) error {
	encoded, err := planYAML(project)
	if err != nil {
		return err
	}
	if err := writeAtomic(r.planPath, encoded, nativeFileOps); err != nil {
		return fmt.Errorf("writing plan file: %w", err)
	}
	return nil
}

func planYAML(project plantypes.Project) ([]byte, error) {
	project.Network.Edge = plantypes.NormalizeNetworkEdge(project.Network.Edge)
	if err := plantypes.ValidateWAFChatBodySizePolicy(project.Network.Edge.WAF.ChatBodySizePolicy); err != nil {
		return nil, fmt.Errorf("invalid plan: %w", err)
	}
	if err := plantypes.ValidateNetworkEdgeWAFRateLimitInPlan(project.Network.Edge.WAF.RateLimitPerFiveMin); err != nil {
		return nil, fmt.Errorf("invalid plan: %w", err)
	}
	return encodeYAML(planFileHeader(), project)
}

// WriteState writes a normalized state file using atomic replacement.
func (r *ProjectRepository) WriteState(project state.Project) error {
	encoded, err := stateYAML(project)
	if err != nil {
		return err
	}
	if err := writeAtomic(r.statePath, encoded, nativeFileOps); err != nil {
		return fmt.Errorf("writing state file: %w", err)
	}
	return nil
}

func stateYAML(project state.Project) ([]byte, error) {
	statejournal.NormalizeProject(&project)
	return encodeYAML(stateFileHeader(), project)
}

// ReadBothProjects reads both files as their typed forms.
// If the plan file is absent, a minimal PlanProject is synthesized from the
// StateProject - matching the existing ReadBoth fallback behaviour.
func (r *ProjectRepository) ReadBothProjects() (stateProj state.Project, plan plantypes.Project, err error) {
	stateProj, err = r.ReadState()
	if err != nil {
		if !errors.Is(err, ErrStateNotFound) {
			return state.Project{}, plantypes.Project{}, err
		}
		// State file absent: treat as empty state and read plan only.
		stateProj = state.Project{}
		plan, err = r.ReadPlan()
		if err != nil {
			return state.Project{}, plantypes.Project{}, err
		}
		return stateProj, plan, nil
	}

	plan, err = r.ReadPlan()
	if err != nil {
		if errors.Is(err, ErrPlanNotFound) {
			return stateProj, planFromState(stateProj), nil
		}
		return state.Project{}, plantypes.Project{}, err
	}

	return stateProj, plan, nil
}

// planFromState synthesizes a minimal PlanProject from a StateProject.
// Used when no plan file exists (state effectively serves as the plan).
// Component plans are reconstructed from IDs/names only - endpoint service_id and
// key endpoint_id/rate_limit_per_min live in lvx-plan.yaml and are not recovered from state.
func planFromState(stateProj state.Project) plantypes.Project {
	pp := plantypes.Project{
		ID:       stateProj.ID,
		Name:     stateProj.Name,
		Desc:     stateProj.Desc,
		Provider: plantypes.Provider{},
		Meta:     stateProj.Meta,
	}

	// Reconstruct minimal provider config from state
	if stateProj.Provider.AWS != nil {
		pp.Provider.AWS = &plantypes.ProviderAWS{
			Region: stateProj.Provider.AWS.Region,
		}
	}

	// Reconstruct network from state if deployed
	if stateProj.Network.Deployed() {
		pp.Network = plantypes.Network{}
	}

	for _, ss := range stateProj.Services {
		pp.Services = append(pp.Services, plantypes.Service{
			Component: plantypes.Component{
				ID:   ss.ID,
				Name: ss.Name,
				Meta: ss.Meta,
			},
		})
	}

	for _, se := range stateProj.Endpoints {
		pp.Endpoints = append(pp.Endpoints, plantypes.Endpoint{
			Component: plantypes.Component{
				ID:   se.ID,
				Meta: se.Meta,
			},
		})
	}

	for _, sk := range stateProj.Keys {
		pp.Keys = append(pp.Keys, plantypes.Key{
			Component: plantypes.Component{
				ID:   sk.ID,
				Meta: sk.Meta,
			},
		})
	}

	return pp
}
