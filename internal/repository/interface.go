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
	plantypes "lvx-deploy/internal/types/plan"
	"lvx-deploy/internal/types/state"
)

// Repository is the minimal read/write interface satisfied by *ProjectRepository.
type Repository interface {
	GetPlanPath() string
	GetStatePath() string
	PlanExists() bool
	StateExists() bool
	ReadPlan() (plantypes.Project, error)
	ReadState() (state.Project, error)
	WritePlan(project plantypes.Project) error
	WriteState(project state.Project) error
	ReadBothProjects() (state.Project, plantypes.Project, error)
	PurgeLocalProjectFiles() error
}
