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

package types

import (
	"time"

	"lvx-deploy/internal/types/common"
	"lvx-deploy/internal/types/state"
)

// Network is the merged runtime representation of the project's network.
type Network struct {
	Plan  NetworkConfig
	State NetworkState

	Meta common.ComponentMeta
}

type NetworkConfig struct {
	Foundation NetworkFoundationConfig
	Edge       NetworkEdgeConfig
}

// EdgeDesired reports whether edge resources should be provisioned.
func (c NetworkConfig) EdgeDesired() bool {
	if c.Edge.OnDeploy == common.ActionDelete {
		return false
	}
	return common.EdgeDesired(c.Edge.Enabled, true)
}

// FoundationDesired reports whether foundation resources should be provisioned.
func (c NetworkConfig) FoundationDesired() bool {
	if c.Foundation.OnDeploy == common.ActionDelete {
		return false
	}
	if c.Foundation.OnDeploy == common.ActionCreate || c.Foundation.OnDeploy == common.ActionUpdate {
		return c.Foundation.Configured()
	}
	return common.FoundationDesired(c.Foundation.Enabled, c.Foundation.Configured())
}

// FoundationCIDR returns the configured VPC CIDR.
func (c NetworkConfig) FoundationCIDR() string {
	return c.Foundation.CIDR
}

// FoundationZoneCount returns the configured zone count.
func (c NetworkConfig) FoundationZoneCount() int {
	return c.Foundation.ZoneCount
}

type NetworkFoundationConfig struct {
	OnDeploy  common.Action
	Enabled   bool
	CIDR      string
	ZoneCount int
}

// Configured reports whether foundation settings are present in the plan.
func (c NetworkFoundationConfig) Configured() bool {
	return c.CIDR != "" || c.ZoneCount > 0
}

type NetworkEdgeConfig struct {
	OnDeploy common.Action
	Enabled  bool
	WAF      NetworkEdgeWAFConfig
	Egress   NetworkEdgeEgressConfig
}

// NetworkEdgeWAFConfig holds plan intent for AWS WAF on the edge ALB.
type NetworkEdgeWAFConfig struct {
	Enabled             bool
	RateLimitPerFiveMin int
	ChatBodySizePolicy  string
}

// WAFEnabled reports whether LVX should manage a Web ACL on the ALB.
func (c NetworkEdgeConfig) WAFEnabled() bool {
	return c.Enabled && c.WAF.Enabled
}

type NetworkEdgeEgressConfig struct {
	NATMode common.NATMode
}

// NATMode returns the configured NAT topology (defaults to single).
func (c NetworkConfig) NATMode() common.NATMode {
	return common.NATModeOrDefault(string(c.Edge.Egress.NATMode))
}

// FoundationDeployNeeded reports whether foundation deploy should run for intent or retry.
func (n *Network) FoundationDeployNeeded() bool {
	if n == nil {
		return false
	}
	if n.Plan.Foundation.OnDeploy == common.ActionDelete {
		return false
	}
	if !n.Plan.FoundationDesired() {
		return false
	}
	if n.Plan.Foundation.OnDeploy == common.ActionCreate {
		return true
	}
	if common.HasOnDeploy(n.Plan.Foundation.OnDeploy) {
		return true
	}
	if !NetworkFoundationComplete(n) {
		return n.State.Status != ""
	}
	return false
}

// EdgeDeployNeeded reports whether edge create should run for intent or retry.
func (n *Network) EdgeDeployNeeded() bool {
	if n == nil || !n.Plan.EdgeDesired() {
		return false
	}
	if n.Plan.Edge.OnDeploy == common.ActionDelete {
		return false
	}
	if NetworkEdgeComplete(n) {
		return n.Plan.Edge.OnDeploy == common.ActionUpdate
	}
	if common.HasOnDeploy(n.Plan.Edge.OnDeploy) {
		return n.Plan.Edge.OnDeploy == common.ActionCreate || n.Plan.Edge.OnDeploy == common.ActionUpdate
	}
	return n.State.Status == NetworkStatusFoundationReady || n.State.Status == NetworkStatusDeploying
}

// EdgeDeleteNeeded reports whether edge teardown was explicitly requested.
func (n *Network) EdgeDeleteNeeded() bool {
	if n == nil {
		return false
	}
	return n.Plan.Edge.OnDeploy == common.ActionDelete && NetworkEdgeComplete(n)
}

const (
	NetworkStatusFoundationReady = state.NetworkStatusFoundationReady
	NetworkStatusReady           = state.NetworkStatusReady
	NetworkStatusDeploying       = state.NetworkStatusDeploying
	NetworkStatusError           = state.NetworkStatusError
	NetworkStatusDeleting        = state.NetworkStatusDeleting
)

type NetworkState struct {
	Status state.NetworkStatus
	Region string
	AWS    *NetworkStateAWS
}

// AWSDeployJournal returns the AWS deploy journal when present.
func (n NetworkState) AWSDeployJournal() *state.AWSDeployJournal {
	if n.AWS == nil {
		return nil
	}
	return n.AWS.DeployJournal
}

// SetAWSDeployJournal stores the AWS deploy journal, creating the AWS block if needed.
func (n *NetworkState) SetAWSDeployJournal(journal *state.AWSDeployJournal) {
	if n.AWS == nil {
		n.AWS = &NetworkStateAWS{}
	}
	n.AWS.DeployJournal = journal
}

type NetworkStateAWS struct {
	Foundation    NetworkStateAWSFoundation
	Edge          *NetworkStateAWSEdge
	DeployJournal *state.AWSDeployJournal
}

type NetworkStateAWSFoundation struct {
	Readiness         NetworkStateAWSFoundationReadiness
	VPC               NetworkStateAWSVPC
	IGW               NetworkStateAWSIGW
	AvailabilityZones []string
	AZCount           int
	Subnets           []NetworkStateAWSSubnet
	RouteTables       []NetworkStateAWSRouteTable
}

type NetworkStateAWSFoundationReadiness struct {
	PublicRouting state.PublicRoutingReadiness
	UpdatedAt     time.Time
}

type NetworkStateAWSEdge struct {
	SecurityGroups     NetworkStateAWSSecurityGroups
	LoadBalancer       *NetworkStateAWSLoadBalancer
	Listeners          []NetworkStateAWSListener
	Certificates       []NetworkStateAWSCertificate
	WAF                *NetworkStateAWSWAF
	NatGatewayID       string
	NatEIPAllocationID string
}

// NetworkStateAWSWAF is the runtime form of deployed LVX-managed WAF state.
type NetworkStateAWSWAF struct {
	ARN                 string
	Associated          bool
	RateLimitPerFiveMin int
	ChatBodySizePolicy  string
}

// NetworkStateAWSCertificate is a project-scoped ACM certificate keyed by hostname.
type NetworkStateAWSCertificate struct {
	Hostname              string
	ARN                   string
	Status                string // PENDING_VALIDATION | ISSUED | FAILED
	ValidationRecordName  string
	ValidationRecordValue string
	ValidationRecordType  string // CNAME
}

type NetworkStateAWSVPC struct {
	ID     string
	CIDR   string
	Status state.ResourceNodeStatus
}

type NetworkStateAWSIGW struct {
	ID     string
	Status state.ResourceNodeStatus
}

type NetworkStateAWSSubnet struct {
	ID               string
	CIDR             string
	AvailabilityZone string
	Public           bool
	Status           state.ResourceNodeStatus
}

type NetworkStateAWSRouteTable struct {
	ID     string
	Public bool
	Status state.ResourceNodeStatus
}

type NetworkStateAWSSecurityGroups struct {
	LoadBalancerSGID string
	BaseSGID         string
}

type NetworkStateAWSLoadBalancer struct {
	ARN     string
	Name    string
	DNSName string
	ZoneID  string
	Scheme  string
}

type NetworkStateAWSListener struct {
	ARN      string
	Port     int
	Protocol string
}
