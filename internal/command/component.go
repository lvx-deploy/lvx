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

package command

import (
	"context"

	"lvx-deploy/internal/types"
	"lvx-deploy/internal/types/common"

	"github.com/spf13/cobra"
)

// ComponentHandler provides the operations shared by component commands.
type ComponentHandler[T any, A AddOptions, E EditOptions] interface {
	ComponentKind() common.ComponentKind
	PlanAdapter() TypedPlanAdapter[T]
	FlagValidator() FlagValidator[A, E]
	Adder() TypedAdder[T, A]
	Updater() TypedUpdater[T, E]
	Deleter() TypedDeleter[T]
	CreateAddOptions() A
	CreateEditOptions() E
	RegisterAddFlags(*cobra.Command, A)
	RegisterEditFlags(*cobra.Command, E)
	BindAddFlags(*cobra.Command, A) error
	BindEditFlags(*cobra.Command, E) error
	ConfigurePositionalArgs(*cobra.Command)
	CapturePositionalArgs([]string, A)
	ConfigureRefPositionalArgs(*cobra.Command)
}

// CommandNameProvider optionally overrides the root cobra command name.
// Defaults to ComponentKind when not implemented.
type CommandNameProvider interface {
	CommandName() string
}

// FlagValidator handles validation for add/edit commands.
// Validation errors are collected and reported together before execution.
type FlagValidator[A AddOptions, E EditOptions] interface {
	ValidateAddFlags(ctx context.Context, opts A) []string
	ValidateEditFlags(ctx context.Context, opts E) []string
}

// PlanAwareFlagValidator validates add/edit flags using the merged project plan
// (for selectors that can match existing plan models by prefix).
type PlanAwareFlagValidator[A AddOptions, E EditOptions] interface {
	ValidateAddFlagsWithPlan(ctx context.Context, opts A, project types.Project) []string
	ValidateEditFlagsWithPlan(ctx context.Context, opts E, project types.Project) []string
}

// Rotator validates whether a component can be rotated.
type Rotator[T any] interface {
	ValidateCanRotate(project types.Project, component T) error
}
