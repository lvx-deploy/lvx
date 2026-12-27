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

	"lvx-deploy/internal/clioutput"
	"lvx-deploy/internal/types"
)

// RotatorProvider is an optional interface for handlers that support key rotation.
type RotatorProvider[T any] interface {
	Rotator() Rotator[T]
}

// AddPostMessageProvider is an optional interface for handlers that show extra
// user-facing messages after a successful add command.
type AddPostMessageProvider[T any, A AddOptions] interface {
	AddPostMessages(ctx context.Context, project *types.Project, component T, opts A) []clioutput.Message
}

// EditPostMessageProvider is an optional interface for handlers that show extra
// user-facing messages after a successful edit command.
type EditPostMessageProvider[T any, E EditOptions] interface {
	EditPostMessages(project *types.Project, component T, opts E) []clioutput.Message
}

// AddConfirmProvider is an optional interface for handlers that require
// additional user confirmation before writing the plan on add.
// AddConfirmPrompts may return multiple ConfirmDialog values; command add merges
// them into one prompt via clioutput.MergeConfirmDialogs.
type AddConfirmProvider[T any, A AddOptions] interface {
	AddConfirmPrompts(project *types.Project, component T, opts A) []clioutput.ConfirmDialog
}

// EditConfirmProvider is an optional interface for handlers that require
// additional user confirmation before writing the plan on edit.
// EditConfirmPrompts may return multiple ConfirmDialog values; command edit merges
// them into one prompt via clioutput.MergeConfirmDialogs.
type EditConfirmProvider[T any, E EditOptions] interface {
	EditConfirmPrompts(project *types.Project, component T, opts E) []clioutput.ConfirmDialog
}

// DuplicateAddConfirmProvider is an optional interface for handlers that warn
// when an add would duplicate an existing asset by resolved identity.
type DuplicateAddConfirmProvider[T any] interface {
	DuplicateAddPrompt(project *types.Project, component T) (prompt string, ok bool)
}

// AddCompanion describes a key created in the same add transaction as an endpoint.
type AddCompanion struct {
	Key types.Key
}

// AddCompanionProvider is an optional interface for handlers that plan additional
// components alongside the primary add result (e.g. endpoint add with --with-key).
type AddCompanionProvider[T any, A AddOptions] interface {
	AddCompanions(project *types.Project, primary T, opts A) ([]AddCompanion, error)
}

// AddCompanionValidator validates a companion component before it is written to the plan.
type AddCompanionValidator interface {
	ValidateAddCompanion(project types.Project, companion AddCompanion) error
}
