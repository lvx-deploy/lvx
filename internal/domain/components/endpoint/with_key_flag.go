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

package endpoint

import (
	"strings"
)

// WithKeyOption captures endpoint add --with-key (optional API key name).
// Absent: no key. --with-key: derive a name. --with-key=name: use name.
type WithKeyOption struct {
	enabled       bool
	explicitName  string
	explicitlySet bool
}

// Enabled reports whether --with-key was passed.
func (o WithKeyOption) Enabled() bool {
	return o.enabled
}

// ExplicitName is the user-supplied key name from --with-key=value, or empty when omitted.
func (o WithKeyOption) ExplicitName() string {
	return o.explicitName
}

// ExplicitlyNamed reports whether the user passed --with-key=<name> (not bare --with-key).
func (o WithKeyOption) ExplicitlyNamed() bool {
	return o.enabled && o.explicitlySet
}

// SetExplicitName replaces the user-supplied key name (--with-key=name).
func (o *WithKeyOption) SetExplicitName(name string) {
	o.explicitName = name
	o.explicitlySet = true
}

// SetPositionalKeyName applies a key name from a second positional argument when
// --with-key was passed without = (pflag NoOptDefVal) and the name followed as argv.
func (o *WithKeyOption) SetPositionalKeyName(name string) {
	if !o.enabled || o.explicitlySet {
		return
	}
	name = strings.TrimSpace(name)
	if name == "" {
		return
	}
	o.explicitName = name
	o.explicitlySet = true
}

type withKeyFlagValue struct {
	option *WithKeyOption
}

func (v *withKeyFlagValue) Set(s string) error {
	v.option.enabled = true
	s = strings.TrimSpace(s)
	if s == "" || strings.EqualFold(s, "true") {
		v.option.explicitName = ""
		v.option.explicitlySet = false
		return nil
	}
	v.option.explicitName = s
	v.option.explicitlySet = true
	return nil
}

func (v *withKeyFlagValue) Type() string {
	return "withKey"
}

func (v *withKeyFlagValue) String() string {
	if !v.option.enabled {
		return ""
	}
	if v.option.explicitlySet {
		return v.option.explicitName
	}
	return "true"
}

// IsBoolFlag allows --with-key without a value (register with NoOptDefVal "true" on the flag).
func (v *withKeyFlagValue) IsBoolFlag() bool {
	return true
}
