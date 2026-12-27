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

// AddOptions and EditOptions expose the common flags required by every command.
type AddOptions interface {
	YesFlag() *bool
	SkipConfirm() bool
	ResolveVerboseFlag() *bool
	ResolveDebugEnabled() bool
}

type EditOptions interface {
	YesFlag() *bool
	SkipConfirm() bool
	ComponentRef() string
	SetComponentRef(string)
	ResolveVerboseFlag() *bool
	ResolveDebugEnabled() bool
}

// BaseAddOptions contains common fields for all component add commands.
// Component-specific add options should embed this struct.
type BaseAddOptions struct {
	Name string
	Desc string

	Yes     bool
	Verbose bool
}

// SkipConfirm reports whether interactive confirmations should be skipped.
func (o *BaseAddOptions) SkipConfirm() bool {
	return o.Yes
}

func (o *BaseAddOptions) YesFlag() *bool            { return &o.Yes }
func (o *BaseAddOptions) ResolveVerboseFlag() *bool { return &o.Verbose }
func (o *BaseAddOptions) ResolveDebugEnabled() bool { return false }

// BaseEditOptions contains common fields for all component edit commands.
// Component-specific edit options should embed this struct.
type BaseEditOptions struct {
	Ref string

	Name *string
	Desc *string

	Yes     bool
	Verbose bool
}

// SkipConfirm reports whether interactive confirmations should be skipped.
func (o *BaseEditOptions) SkipConfirm() bool {
	return o.Yes
}

func (o *BaseEditOptions) YesFlag() *bool            { return &o.Yes }
func (o *BaseEditOptions) ResolveVerboseFlag() *bool { return &o.Verbose }
func (o *BaseEditOptions) ResolveDebugEnabled() bool { return false }
func (o *BaseEditOptions) ComponentRef() string      { return o.Ref }

// BaseDeleteOptions contains common fields for all component delete commands.
// All components use the same delete options pattern.
type BaseDeleteOptions struct {
	Ref string

	Yes     bool
	Cascade bool
}

// BaseRestoreOptions contains common fields for all component restore commands.
type BaseRestoreOptions struct {
	Ref string
}

// BaseRotateOptions contains common fields for all component rotate commands.
type BaseRotateOptions struct {
	Ref string
}

type ScalingOptions struct {
	MinInstances      *int
	MaxInstances      *int
	ConcurrencyTarget *float64
}

func (o *BaseEditOptions) SetComponentRef(ref string)    { o.Ref = ref }
func (o *BaseDeleteOptions) SetComponentRef(ref string)  { o.Ref = ref }
func (o *BaseRestoreOptions) SetComponentRef(ref string) { o.Ref = ref }
func (o *BaseRotateOptions) SetComponentRef(ref string)  { o.Ref = ref }
