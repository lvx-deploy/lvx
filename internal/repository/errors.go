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
	"lvx-deploy/internal/defaults"
)

// Standard errors returned by repository operations
var (
	// ErrPlanNotFound indicates the plan file does not exist
	ErrPlanNotFound = fmt.Errorf("%s not found", defaults.PlanFileName)

	// ErrStateNotFound indicates the state file does not exist
	ErrStateNotFound = fmt.Errorf("%s not found", defaults.StateFileName)

	// ErrInvalidProject indicates the project structure is invalid
	ErrInvalidProject = errors.New("invalid project structure")

	// ErrInvalidProjectID indicates the project ID format is invalid
	ErrInvalidProjectID = errors.New("invalid project ID")
)
