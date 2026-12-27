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
	"strings"
)

// NATMode selects the NAT Gateway topology for edge private-subnet egress.
type NATMode string

const (
	NATModeSingle NATMode = "single"
	NATModePerAZ  NATMode = "per_az"
)

// NATModeDefault is the default NAT topology for new projects.
func NATModeDefault() NATMode {
	return NATModeSingle
}

// NATModeOrDefault returns mode when set, otherwise single.
func NATModeOrDefault(mode string) NATMode {
	m := NATMode(strings.TrimSpace(mode))
	if m == "" {
		return NATModeDefault()
	}
	return m
}

// ParseNATMode validates and parses a NAT mode string from CLI flags.
func ParseNATMode(value string) (NATMode, error) {
	m := NATMode(strings.TrimSpace(strings.ToLower(value)))
	if m == "" {
		return NATModeDefault(), nil
	}
	switch m {
	case NATModeSingle, NATModePerAZ:
		return m, nil
	default:
		return "", fmt.Errorf("invalid nat mode %q: must be single or per_az", value)
	}
}

// NATGatewayCount returns how many NAT Gateways (and EIPs) edge should provision.
func NATGatewayCount(mode NATMode, zoneCount int) int {
	if zoneCount < 1 {
		return 1
	}
	if mode == NATModePerAZ {
		return zoneCount
	}
	return 1
}

// PrivateRouteTableCount returns how many private route tables edge should provision.
func PrivateRouteTableCount(mode NATMode, zoneCount int) int {
	return NATGatewayCount(mode, zoneCount)
}
