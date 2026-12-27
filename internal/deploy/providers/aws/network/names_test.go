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

package network

import (
	"testing"

	"lvx-deploy/internal/id"
)

func TestNetworkResourceNames(t *testing.T) {
	const prj = "prj-vzfwgjd7"
	if got := networkFoundationVPCName(prj); got != "lvx-prj-vzfwgjd7-foundation-vpc" {
		t.Fatalf("VPC name = %q", got)
	}
	if got := networkEdgeALBName(prj); got != "lvx-prj-vzfwgjd7-edge-alb" {
		t.Fatalf("ALB name = %q", got)
	}
	if got := networkEdgeALBSGName(prj); got != "lvx-prj-vzfwgjd7-edge-alb-sg" {
		t.Fatalf("ALB SG name = %q", got)
	}
}

func TestNetworkEdgeNames_WithinELBLimits(t *testing.T) {
	// Longest standard project ID (prj- + SuffixLength).
	prj := id.ProjectIDPrefix + "-" + "01234567"
	elbNames := []string{
		networkEdgeNATEIPName(prj, 0),
		networkEdgeNATGatewayName(prj, 0),
		networkEdgeALBName(prj),
		networkEdgeALBSGName(prj),
		networkEdgeBaseSGName(prj),
	}
	for _, name := range elbNames {
		if len(name) > 32 {
			t.Fatalf("ELB-related name %q exceeds 32-char limit (len=%d)", name, len(name))
		}
	}
}
