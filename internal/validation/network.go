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

package validation

import (
	"fmt"
	"net"
	"strings"

	"lvx-deploy/internal/flags"
	"lvx-deploy/internal/types/common"
	"lvx-deploy/internal/types/plan"
)

// VPCCIDR validates an IPv4 private CIDR suitable for an AWS VPC.
// Rules: valid IPv4 CIDR, network-aligned, RFC 1918 space, prefix /16–/28.
func VPCCIDR(cidr string) error {
	c := strings.TrimSpace(cidr)
	if c == "" {
		return nil
	}

	ip, ipNet, err := net.ParseCIDR(c)
	if err != nil || ipNet == nil {
		return fmt.Errorf("invalid --cidr %q: must be a valid CIDR like %s", cidr, plan.DefaultNetworkCIDR)
	}

	ip4 := ip.To4()
	if ip4 == nil {
		return fmt.Errorf("invalid --cidr %q: only IPv4 CIDRs are supported (e.g. %s)", cidr, plan.DefaultNetworkCIDR)
	}

	// Ensure network-aligned input (net.ParseCIDR silently normalizes, e.g. 10.0.1.5/16 → 10.0.0.0/16).
	if !ip4.Equal(ipNet.IP.To4()) {
		return fmt.Errorf("invalid --cidr %q: must be network-aligned (e.g. %s, not 10.77.1.5/16)", cidr, plan.DefaultNetworkCIDR)
	}

	ones, bits := ipNet.Mask.Size()
	if bits != 32 {
		return fmt.Errorf("invalid --cidr %q: only IPv4 CIDRs are supported", cidr)
	}
	if ones < 16 || ones > 28 {
		return fmt.Errorf("invalid --cidr %q: AWS VPC CIDR prefix must be between /16 and /28", cidr)
	}

	if !isRFC1918(ip4) {
		return fmt.Errorf("invalid --cidr %q: must be in private RFC 1918 space (10.0.0.0/8, 172.16.0.0/12, or 192.168.0.0/16)", cidr)
	}

	return nil
}

// NetworkEdgeEgressNATMode validates the desired NAT mode string.
func NetworkEdgeEgressNATMode(value string) error {
	if _, err := common.ParseNATMode(value); err != nil {
		return fmt.Errorf("invalid --%s: %w", flags.NetworkEdgeEgressNATMode, err)
	}
	return nil
}

// NetworkEdgeEnabled validates the desired network edge enabled flag string.
func NetworkEdgeEnabled(value string) error {
	if _, err := common.ParseEdgeEnabled(value); err != nil {
		return fmt.Errorf("invalid --%s: %w", flags.NetworkEdgeEnabled, err)
	}
	return nil
}

// NetworkZoneCount validates the number of AWS availability zones (1–6).
func NetworkZoneCount(n int) error {
	if n < 1 || n > 6 {
		return fmt.Errorf("invalid --zone-count %d: must be between 1 and 6 (AWS supports up to 6 availability zones per region)", n)
	}
	return nil
}

func isRFC1918(ip net.IP) bool {
	ip4 := ip.To4()
	if ip4 == nil {
		return false
	}
	switch {
	case ip4[0] == 10:
		return true
	case ip4[0] == 172 && ip4[1] >= 16 && ip4[1] <= 31:
		return true
	case ip4[0] == 192 && ip4[1] == 168:
		return true
	}
	return false
}
