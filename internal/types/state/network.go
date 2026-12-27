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

package state

type NetworkStatus string

const (
	NetworkStatusFoundationReady NetworkStatus = "FOUNDATION_READY"
	NetworkStatusReady           NetworkStatus = "READY"
	NetworkStatusDeploying       NetworkStatus = "DEPLOYING"
	NetworkStatusError           NetworkStatus = "ERROR"
	NetworkStatusDeleting        NetworkStatus = "DELETING"
)

type Network struct {
	Status NetworkStatus `json:"status,omitempty" yaml:"status,omitempty"`

	AWS *NetworkAWS `json:"aws,omitempty" yaml:"aws,omitempty"`
}

// Deployed reports whether network resources are recorded in state.
func (n Network) Deployed() bool {
	return n.Status != ""
}

// EdgeResourcesPresent reports whether edge load-balancer resources are recorded in state.
func (n Network) EdgeResourcesPresent() bool {
	if n.AWS == nil {
		return false
	}
	lb := n.AWS.Edge.LoadBalancer
	return lb != nil && lb.ARN != ""
}

// EdgeDeployed reports whether edge is fully ready or edge resources are present in state.
func (n Network) EdgeDeployed() bool {
	if n.Status == NetworkStatusReady {
		return true
	}
	return n.EdgeResourcesPresent()
}

type NetworkAWS struct {
	Foundation    NetworkAWSFoundation `json:"foundation" yaml:"foundation"`
	Edge          NetworkAWSEdge       `json:"edge" yaml:"edge"`
	DeployJournal *AWSDeployJournal    `json:"deploy_journal,omitempty" yaml:"deploy_journal,omitempty"`
}

type NetworkAWSFoundation struct {
	Readiness         NetworkFoundationReadiness `json:"readiness,omitempty" yaml:"readiness,omitempty"`
	VPC               NetworkVPC                 `json:"vpc,omitempty" yaml:"vpc,omitempty"`
	IGW               NetworkIGW                 `json:"igw,omitempty" yaml:"igw,omitempty"`
	AvailabilityZones []string                   `json:"availability_zones,omitempty" yaml:"availability_zones,omitempty"`
	AZCount           int                        `json:"az_count,omitempty" yaml:"az_count,omitempty"`
	Subnets           []NetworkSubnet            `json:"subnets,omitempty" yaml:"subnets,omitempty"`
	RouteTables       []NetworkRouteTable        `json:"route_tables,omitempty" yaml:"route_tables,omitempty"`
}

type NetworkAWSEdge struct {
	SecurityGroups *NetworkSecurityGroups `json:"security_groups,omitempty" yaml:"security_groups,omitempty"`
	LoadBalancer   *NetworkLoadBalancer   `json:"load_balancer,omitempty" yaml:"load_balancer,omitempty"`
	Listeners      []NetworkListener      `json:"listeners,omitempty" yaml:"listeners,omitempty"`
	Certificates   []NetworkCertificate   `json:"certificates,omitempty" yaml:"certificates,omitempty"`
	WAF            *NetworkEdgeWAF        `json:"waf,omitempty" yaml:"waf,omitempty"`
}

// NetworkEdgeWAF records the deployed LVX-managed Web ACL state.
type NetworkEdgeWAF struct {
	ARN                 string `json:"arn" yaml:"arn"`
	Associated          bool   `json:"associated" yaml:"associated"`
	RateLimitPerFiveMin int    `json:"rate_limit_per_5_min" yaml:"rate_limit_per_5_min"`
	ChatBodySizePolicy  string `json:"chat_body_size_policy,omitempty" yaml:"chat_body_size_policy,omitempty"`
}

// NetworkCertificate is a project-scoped ACM certificate keyed by hostname.
// Shared across endpoints that use the same custom hostname.
type NetworkCertificate struct {
	Hostname              string `json:"hostname" yaml:"hostname"`
	ARN                   string `json:"arn" yaml:"arn"`
	Status                string `json:"status" yaml:"status"` // PENDING_VALIDATION | ISSUED | FAILED
	ValidationRecordName  string `json:"validation_record_name,omitempty" yaml:"validation_record_name,omitempty"`
	ValidationRecordValue string `json:"validation_record_value,omitempty" yaml:"validation_record_value,omitempty"`
	ValidationRecordType  string `json:"validation_record_type,omitempty" yaml:"validation_record_type,omitempty"` // CNAME
}

type NetworkVPC struct {
	ID     string             `json:"id" yaml:"id"`
	CIDR   string             `json:"cidr" yaml:"cidr"`
	Status ResourceNodeStatus `json:"status,omitempty" yaml:"status,omitempty"`
}

type NetworkIGW struct {
	ID     string             `json:"id" yaml:"id"`
	Status ResourceNodeStatus `json:"status,omitempty" yaml:"status,omitempty"`
}

type NetworkSubnet struct {
	ID               string             `json:"id" yaml:"id"`
	CIDR             string             `json:"cidr" yaml:"cidr"`
	AvailabilityZone string             `json:"availability_zone" yaml:"availability_zone"`
	Public           bool               `json:"public" yaml:"public"`
	Status           ResourceNodeStatus `json:"status,omitempty" yaml:"status,omitempty"`
}

type NetworkRouteTable struct {
	ID     string             `json:"id" yaml:"id"`
	Public bool               `json:"public" yaml:"public"`
	Status ResourceNodeStatus `json:"status,omitempty" yaml:"status,omitempty"`
}

type NetworkSecurityGroups struct {
	LoadBalancerSGID string `json:"load_balancer_sg_id,omitempty" yaml:"load_balancer_sg_id,omitempty"`
	BaseSGID         string `json:"base_sg_id,omitempty" yaml:"base_sg_id,omitempty"`
}

type NetworkLoadBalancer struct {
	ARN     string `json:"arn" yaml:"arn"`
	Name    string `json:"name" yaml:"name"`
	DNSName string `json:"dns_name" yaml:"dns_name"`
	ZoneID  string `json:"zone_id,omitempty" yaml:"zone_id,omitempty"`
	Scheme  string `json:"scheme,omitempty" yaml:"scheme,omitempty"`
}

type NetworkListener struct {
	ARN      string `json:"arn" yaml:"arn"`
	Port     int    `json:"port" yaml:"port"`
	Protocol string `json:"protocol" yaml:"protocol"`
}
