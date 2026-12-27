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
	"fmt"
	"strings"

	"lvx-deploy/internal/defaults"
)

// networkFoundationPrefix is the AWS Name tag prefix for VPC foundation resources.
func networkFoundationPrefix(projectID string) string {
	projectID = strings.TrimSpace(projectID)
	if projectID == "" {
		return ""
	}
	return fmt.Sprintf("%s-%s-foundation", defaults.AWSNamePrefix, projectID)
}

// networkEdgePrefix is the AWS Name tag / resource name prefix for network edge
// resources (ALB, edge security groups, NAT). ELBv2 names must stay within 32 chars.
func networkEdgePrefix(projectID string) string {
	projectID = strings.TrimSpace(projectID)
	if projectID == "" {
		return ""
	}
	return fmt.Sprintf("%s-%s-edge", defaults.AWSNamePrefix, projectID)
}

func networkFoundationVPCName(projectID string) string {
	return networkFoundationPrefix(projectID) + "-vpc"
}

func networkFoundationIGWName(projectID string) string {
	return networkFoundationPrefix(projectID) + "-igw"
}

func networkFoundationSubnetName(projectID, subnetType string, index int) string {
	return fmt.Sprintf("%s-%s-%d", networkFoundationPrefix(projectID), subnetType, index)
}

func networkFoundationPublicRTName(projectID string) string {
	return networkFoundationPrefix(projectID) + "-public-rt"
}

func networkFoundationPrivateRTName(projectID string, index int) string {
	return fmt.Sprintf("%s-private-rt-%d", networkFoundationPrefix(projectID), index)
}

func networkEdgeNATEIPName(projectID string, index int) string {
	return fmt.Sprintf("%s-nat-eip-%d", networkEdgePrefix(projectID), index)
}

func networkEdgeNATGatewayName(projectID string, index int) string {
	return fmt.Sprintf("%s-nat-%d", networkEdgePrefix(projectID), index)
}

func networkEdgeALBName(projectID string) string {
	return networkEdgePrefix(projectID) + "-alb"
}

func networkEdgeWAFName(projectID string) string {
	return networkEdgePrefix(projectID) + "-waf"
}

func networkEdgeALBSGName(projectID string) string {
	return networkEdgePrefix(projectID) + "-alb-sg"
}

func networkEdgeBaseSGName(projectID string) string {
	return networkEdgePrefix(projectID) + "-base"
}
