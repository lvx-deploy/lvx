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

package image

import (
	"maps"

	"lvx-deploy/internal/command"
	"lvx-deploy/internal/instancepolicy"
	"lvx-deploy/internal/types/common"
	"lvx-deploy/internal/types/plan"
	"lvx-deploy/internal/validation"
)

type ImageAddOptions struct {
	command.BaseAddOptions
	Model                          string
	Runtime                        string
	InstanceType                   string
	RuntimeArgs, RemoveRuntimeArgs []string

	appliedFixes []string

	ResolveDebug bool

	runtimeLinked   bool
	runtimeResolved bool

	instanceJumpSection string
	instanceJumpSkip    string

	instanceOfferings instancepolicy.Snapshot
}

type ImageEditOptions struct {
	command.BaseEditOptions

	Model                          string
	ModelSet                       bool
	Runtime                        string
	RuntimeSet                     bool
	InstanceType                   string
	InstanceTypeSet                bool
	RuntimeArgs, RemoveRuntimeArgs []string

	ResolveDebug bool

	instanceOfferings instancepolicy.Snapshot
}

func (o *ImageAddOptions) ResolveDebugFlag() *bool { return &o.ResolveDebug }

func (o *ImageEditOptions) ResolveDebugFlag() *bool { return &o.ResolveDebug }

func (o *ImageAddOptions) ResolveDebugEnabled() bool  { return o.ResolveDebug }
func (o *ImageEditOptions) ResolveDebugEnabled() bool { return o.ResolveDebug }

func (o *ImageEditOptions) tuningChanged() bool {
	return len(o.RuntimeArgs)+len(o.RemoveRuntimeArgs) > 0
}

func (o *ImageEditOptions) settings(s plan.ImageInference) (plan.ImageInference, error) {
	set, remove, err := validation.RuntimeArgEdits(o.RuntimeArgs, o.RemoveRuntimeArgs)
	if err != nil {
		return s, err
	}
	args := common.RuntimeArgs{}
	maps.Copy(args, s.RuntimeArgs)
	for _, key := range remove {
		delete(args, key)
	}
	maps.Copy(args, set)
	s.RuntimeArgs = args
	return s, validation.Inference(s)
}
