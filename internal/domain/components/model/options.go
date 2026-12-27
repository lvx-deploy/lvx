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

package model

import (
	"lvx-deploy/internal/command"
)

// ModelAddOptions extends BaseAddOptions with model-specific fields
type ModelAddOptions struct {
	command.BaseAddOptions

	// Ref is the HuggingFace model reference (org/model or org/model:revision)
	Ref string

	// ResolveDebug enables raw HTTP response dumps during Hugging Face resolve (see --debug)
	ResolveDebug bool
}

// ModelEditOptions extends BaseEditOptions with model-specific fields
type ModelEditOptions struct {
	command.BaseEditOptions

	// SourceRef is the HuggingFace model ref from --ref (-r); BaseEditOptions.Ref is the plan component target
	SourceRef    string
	SourceRefSet bool

	ResolveDebug bool
}

func (o *ModelAddOptions) ResolveDebugFlag() *bool { return &o.ResolveDebug }

func (o *ModelEditOptions) ResolveDebugFlag() *bool { return &o.ResolveDebug }

func (o *ModelAddOptions) ResolveDebugEnabled() bool  { return o.ResolveDebug }
func (o *ModelEditOptions) ResolveDebugEnabled() bool { return o.ResolveDebug }
