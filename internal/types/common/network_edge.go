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

package common

import (
	"fmt"
	"strconv"
	"strings"
)

// EdgeEnabledDefault is the default desired edge state for a new network.
func EdgeEnabledDefault() bool {
	return true
}

// NormalizeEdgeEnabled returns the effective enabled flag for a plan edge block.
func NormalizeEdgeEnabled(enabled bool, edgeBlockPresent bool) bool {
	if !edgeBlockPresent {
		return EdgeEnabledDefault()
	}
	return enabled
}

// EdgeDesired reports whether edge resources (ALB, NAT egress, listener, etc.) should be provisioned.
func EdgeDesired(enabled bool, edgeBlockPresent bool) bool {
	return NormalizeEdgeEnabled(enabled, edgeBlockPresent)
}

// ParseEdgeEnabled validates and parses an edge enabled string from CLI flags.
func ParseEdgeEnabled(value string) (bool, error) {
	v := strings.TrimSpace(strings.ToLower(value))
	if v == "" {
		return EdgeEnabledDefault(), nil
	}
	enabled, err := strconv.ParseBool(v)
	if err != nil {
		return false, fmt.Errorf("invalid edge enabled %q: must be true or false", value)
	}
	return enabled, nil
}
