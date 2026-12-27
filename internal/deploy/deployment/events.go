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

package deployment

import (
	"context"

	"lvx-deploy/internal/types/common"
	"lvx-deploy/internal/types/state"
)

// Standard skip reasons for audit-satisfied deploy/delete steps (shown after "Skipping … -").
const (
	StepSkipReasonAlreadyExists  = "already exists in AWS"
	StepSkipReasonAlreadyRemoved = "already removed in AWS"
)

// NetworkDeployStepObserver receives per-step execution updates during network deploy.
type NetworkDeployStepObserver func(ctx context.Context, event StepEvent) error

// StepEvent is the common journal progress payload. Component and Operation
// describe the producer boundary; persisted journal records retain their existing shape.
type StepEvent struct {
	Component   common.ComponentKind `json:"component,omitempty"`
	ComponentID string               `json:"component_id,omitempty"`
	Operation   string               `json:"operation,omitempty"`
	StepKey     string               `json:"step_key"`
	StepName    string               `json:"step_name"`
	Status      state.Status         `json:"status"`
	Message     string               `json:"message,omitempty"`
	Error       string               `json:"error,omitempty"`
	Timestamp   string               `json:"timestamp,omitempty"`
}
