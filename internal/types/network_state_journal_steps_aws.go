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

import "fmt"

// --------------------
// Canonical Step Keys
// --------------------
//
// These are stable identifiers for journaling/resume + mapping to UI text.
// They should not change casually; if you rename/replace them, treat as a schema migration.

const (
	// Deploy (high-level)
	StepAWSDeployStart    = "aws.deploy.start"
	StepAWSDeployComplete = "aws.deploy.complete"

	// Network (create)
	StepAWSCreateVPC                = "aws.network.create_vpc"
	StepAWSCreateIGW                = "aws.network.create_igw"
	StepAWSCreateSubnetsPublic      = "aws.network.create_subnets_public"
	StepAWSCreateSubnetsPrivate     = "aws.network.create_subnets_private" // if/when used
	StepAWSCreateRouteTablesPublic  = "aws.network.create_route_tables_public"
	StepAWSCreateRouteTablesPrivate = "aws.network.create_route_tables_private" // if/when used
	StepAWSAttachIGWRoutesPublic    = "aws.network.attach_igw_routes_public"
	StepAWSAssociateRoutesPublic    = "aws.network.associate_routes_public"
	StepAWSCreateSecurityGroups     = "aws.network.create_security_groups"

	// Staging (create)
	StepAWSCreateStagingBucket = "aws.staging.create_bucket"

	// Edge (create)
	StepAWSCreateNATEIP           = "aws.edge.egress.create_nat_eip"
	StepAWSCreateNATGateway       = "aws.edge.egress.create_nat_gateway"
	StepAWSAttachNATRoutesPrivate = "aws.network.attach_nat_routes_private"
	StepAWSAssociateRoutesPrivate = "aws.network.associate_routes_private"
	StepAWSCreateALB              = "aws.edge.create_alb"
	StepAWSCreateTargetGroup      = "aws.edge.create_target_group"
	StepAWSCreateListenerHTTP     = "aws.edge.create_listener_http"
	StepAWSReconcileEdgeWAF       = "aws.edge.waf.reconcile"
	StepAWSCreateListenerHTTPS    = "aws.edge.create_listener_https"    // if/when TLS exists
	StepAWSConfigureListenerRules = "aws.edge.configure_listener_rules" // if/when you add rules

	// Delete (high-level)
	StepAWSDeleteStart    = "aws.delete.start"
	StepAWSDeleteComplete = "aws.delete.complete"

	// Edge (delete)
	StepAWSDeleteListenerHTTPS                 = "aws.edge.delete_listener_https"
	StepAWSDeleteListenerHTTP                  = "aws.edge.delete_listener_http"
	StepAWSDeleteEdgeWAF                       = "aws.edge.delete_waf"
	StepAWSDeleteTargetGroup                   = "aws.edge.delete_target_group"
	StepAWSDeleteALB                           = "aws.edge.delete_alb"
	StepAWSDeleteRouteTableAssociationsPrivate = "aws.network.delete_route_table_associations_private"
	StepAWSDeleteNATGateway                    = "aws.edge.egress.delete_nat_gateway"
	StepAWSReleaseNATEIP                       = "aws.edge.egress.release_nat_eip"

	// Staging (delete)
	StepAWSDeleteStagingBucket = "aws.staging.delete_bucket"

	// Network (delete)
	StepAWSDeleteSecurityGroups         = "aws.network.delete_security_groups"
	StepAWSDeleteRouteTableAssociations = "aws.network.delete_route_table_associations" // if you manage/track them
	StepAWSDeleteRouteTablesPublic      = "aws.network.delete_route_tables_public"
	StepAWSDeleteRouteTablesPrivate     = "aws.network.delete_route_tables_private"
	StepAWSDeleteSubnetsPublic          = "aws.network.delete_subnets_public"
	StepAWSDeleteSubnetsPrivate         = "aws.network.delete_subnets_private"
	StepAWSDetachDeleteIGW              = "aws.network.detach_delete_igw"
	StepAWSDeleteVPC                    = "aws.network.delete_vpc"

	// Rollback (best-effort)
	StepAWSRollbackStart    = "aws.rollback.start"
	StepAWSRollbackComplete = "aws.rollback.complete"
	StepAWSRollbackEdge     = "aws.rollback.edge"
	StepAWSRollbackStaging  = "aws.rollback.staging"
	StepAWSRollbackNetwork  = "aws.rollback.network"
)

type StepGroup string

const (
	StepGroupLifecycle StepGroup = "lifecycle"
	StepGroupNetwork   StepGroup = "network"
	StepGroupStaging   StepGroup = "staging"
	StepGroupEdge      StepGroup = "edge"
	StepGroupRollback  StepGroup = "rollback"
)

type StepMeta struct {
	Group StepGroup `json:"group" yaml:"group"`

	// Order within a visual/rendering group.
	// This is especially helpful for verbose rendering and stable grouping in the CLI.
	Order int `json:"order" yaml:"order"`

	// Whether this step should normally be shown in plan/deploy output.
	// Useful if you later want to hide purely internal lifecycle markers from some views.
	Visible bool `json:"visible" yaml:"visible"`
}

type StepOpTemplate struct {
	Key   string `json:"key" yaml:"key"`
	Label string `json:"label" yaml:"label"`
}

// NetworkSteps owns both presentation and execution sequences. Public-plan and
// resource-execution sequences intentionally differ: public routing substeps are
// performed inside configureRouteTables; delete retains its existing AWS order.
var NetworkSteps = newStepCatalog([]StepDescriptor{
	{Key: StepAWSDeployStart, Name: "Starting Deployment", Meta: StepMeta{Group: StepGroupLifecycle, Order: 1, Visible: false}, Phase: StepPhaseLifecycle, Placements: []StepPlacement{{Sequence: StepSequenceDeploy, Position: 1}}},
	{Key: StepAWSCreateVPC, Name: "Create VPC", Meta: StepMeta{Group: StepGroupNetwork, Order: 1, Visible: true}, Phase: StepPhaseProvision, Placements: []StepPlacement{{Sequence: StepSequenceDeploy, Position: 2}, {Sequence: StepSequenceFoundation, Position: 1}, {Sequence: StepSequenceFoundationApply, Position: 1}}, Ops: []StepOpTemplate{{Key: "create_vpc", Label: "Create VPC"}}},
	{Key: StepAWSCreateIGW, Name: "Create Internet Gateway", Meta: StepMeta{Group: StepGroupNetwork, Order: 2, Visible: true}, Phase: StepPhaseProvision, Placements: []StepPlacement{{Sequence: StepSequenceDeploy, Position: 3}, {Sequence: StepSequenceFoundation, Position: 2}, {Sequence: StepSequenceFoundationApply, Position: 2}}, Ops: []StepOpTemplate{{Key: "create_igw", Label: "Create Internet Gateway"},
		{Key: "attach_igw", Label: "Attach Internet Gateway to VPC"},
	}},
	{Key: StepAWSCreateSubnetsPublic, Name: "Create public subnets", Meta: StepMeta{Group: StepGroupNetwork, Order: 3, Visible: true}, Phase: StepPhaseProvision, Placements: []StepPlacement{{Sequence: StepSequenceDeploy, Position: 4}, {Sequence: StepSequenceFoundation, Position: 3}, {Sequence: StepSequenceFoundationApply, Position: 3}}, Ops: []StepOpTemplate{{Key: "create_public_subnets", Label: "Create public subnets"}}},
	{Key: StepAWSCreateRouteTablesPublic, Name: "Create public route tables", Meta: StepMeta{Group: StepGroupNetwork, Order: 5, Visible: true}, Phase: StepPhaseProvision, Placements: []StepPlacement{{Sequence: StepSequenceDeploy, Position: 5}, {Sequence: StepSequenceFoundation, Position: 4}, {Sequence: StepSequenceFoundationApply, Position: 4}}, Ops: []StepOpTemplate{{Key: "create_public_route_tables", Label: "Create public route tables"}}},
	{Key: StepAWSAttachIGWRoutesPublic, Name: "Create Internet Gateway routes", Meta: StepMeta{Group: StepGroupNetwork, Order: 7, Visible: true}, Phase: StepPhaseProvision, Placements: []StepPlacement{{Sequence: StepSequenceDeploy, Position: 6}, {Sequence: StepSequenceFoundation, Position: 5}}, Ops: []StepOpTemplate{{Key: "create_igw_routes_public", Label: "Create Internet Gateway routes"}}},
	{Key: StepAWSAssociateRoutesPublic, Name: "Associate route tables to subnets", Meta: StepMeta{Group: StepGroupNetwork, Order: 8, Visible: true}, Phase: StepPhaseProvision, Placements: []StepPlacement{{Sequence: StepSequenceDeploy, Position: 7}, {Sequence: StepSequenceFoundation, Position: 6}}, Ops: []StepOpTemplate{{Key: "associate_public_route_tables", Label: "Associate route tables to subnets"}}},
	{Key: StepAWSCreateSecurityGroups, Name: "Create security groups", Meta: StepMeta{Group: StepGroupNetwork, Order: 9, Visible: true}, Phase: StepPhaseProvision, Placements: []StepPlacement{{Sequence: StepSequenceDeploy, Position: 8}, {Sequence: StepSequenceEdge, Position: 1}, {Sequence: StepSequenceEdgeApply, Position: 1}}, Ops: []StepOpTemplate{{Key: "create_security_groups", Label: "Create security groups"},
		{Key: "configure_security_group_ingress", Label: "Configure ingress rules"},
		{Key: "configure_security_group_egress", Label: "Configure egress rules"},
	}},
	{Key: StepAWSCreateNATEIP, Name: "Allocate NAT Elastic IP", Meta: StepMeta{Group: StepGroupEdge, Order: 1, Visible: true}, Phase: StepPhaseProvision, Placements: []StepPlacement{{Sequence: StepSequenceDeploy, Position: 9}, {Sequence: StepSequenceEdge, Position: 2}, {Sequence: StepSequenceEdgeApply, Position: 2}}, Ops: []StepOpTemplate{{Key: "allocate_nat_eip", Label: "Allocate Elastic IP for NAT"}}},
	{Key: StepAWSCreateNATGateway, Name: "Create NAT Gateway", Meta: StepMeta{Group: StepGroupEdge, Order: 2, Visible: true}, Phase: StepPhaseProvision, Placements: []StepPlacement{{Sequence: StepSequenceDeploy, Position: 10}, {Sequence: StepSequenceEdge, Position: 3}, {Sequence: StepSequenceEdgeApply, Position: 3}}, Ops: []StepOpTemplate{{Key: "create_nat_gateway", Label: "Create NAT Gateway"},
		{Key: "wait_nat_gateway_available", Label: "Wait for NAT Gateway to become available (may take a few minutes)"},
	}},
	{Key: StepAWSCreateRouteTablesPrivate, Name: "Create private route tables", Meta: StepMeta{Group: StepGroupEdge, Order: 3, Visible: true}, Phase: StepPhaseProvision, Placements: []StepPlacement{{Sequence: StepSequenceDeploy, Position: 11}, {Sequence: StepSequenceEdge, Position: 4}, {Sequence: StepSequenceEdgeApply, Position: 4}}, Ops: []StepOpTemplate{{Key: "create_private_route_tables", Label: "Creating private route tables"}}},
	{Key: StepAWSAttachNATRoutesPrivate, Name: "Create private NAT routes", Meta: StepMeta{Group: StepGroupEdge, Order: 4, Visible: true}, Phase: StepPhaseProvision, Placements: []StepPlacement{{Sequence: StepSequenceDeploy, Position: 12}, {Sequence: StepSequenceEdge, Position: 5}, {Sequence: StepSequenceEdgeApply, Position: 5}}, Ops: []StepOpTemplate{{Key: "create_nat_routes_private", Label: "Create NAT routes in private route table"}}},
	{Key: StepAWSAssociateRoutesPrivate, Name: "Associate private route table to subnets", Meta: StepMeta{Group: StepGroupEdge, Order: 5, Visible: true}, Phase: StepPhaseProvision, Placements: []StepPlacement{{Sequence: StepSequenceDeploy, Position: 13}, {Sequence: StepSequenceEdge, Position: 6}, {Sequence: StepSequenceEdgeApply, Position: 6}}, Ops: []StepOpTemplate{{Key: "associate_private_route_tables", Label: "Associate private route table to subnets"}}},
	{Key: StepAWSCreateALB, Name: "Create load balancer", Meta: StepMeta{Group: StepGroupEdge, Order: 6, Visible: true}, Phase: StepPhaseProvision, Placements: []StepPlacement{{Sequence: StepSequenceDeploy, Position: 14}, {Sequence: StepSequenceEdge, Position: 7}, {Sequence: StepSequenceEdgeApply, Position: 7}}, Ops: []StepOpTemplate{{Key: "create_alb", Label: "Create load balancer"},
		{Key: "wait_alb_active", Label: "Wait for load balancer to become active"},
	}},
	{Key: StepAWSCreateListenerHTTP, Name: "Create listener", Meta: StepMeta{Group: StepGroupEdge, Order: 8, Visible: true}, Phase: StepPhaseProvision, Placements: []StepPlacement{{Sequence: StepSequenceDeploy, Position: 15}, {Sequence: StepSequenceEdge, Position: 8}, {Sequence: StepSequenceEdgeApply, Position: 8}}, Ops: []StepOpTemplate{{Key: "create_http_listener", Label: "Create HTTP listener"}}},
	{Key: StepAWSReconcileEdgeWAF, Name: "Configure WAF on load balancer", Meta: StepMeta{Group: StepGroupEdge, Order: 9, Visible: true}, Phase: StepPhaseProvision, Placements: []StepPlacement{{Sequence: StepSequenceDeploy, Position: 16}, {Sequence: StepSequenceEdge, Position: 9}, {Sequence: StepSequenceEdgeApply, Position: 9}}, Ops: []StepOpTemplate{{Key: "reconcile_edge_waf", Label: "Configure WAF on load balancer"}}},
	{Key: StepAWSDeployComplete, Name: "Deployment complete", Meta: StepMeta{Group: StepGroupLifecycle, Order: 999, Visible: false}, Phase: StepPhaseLifecycle, Placements: []StepPlacement{{Sequence: StepSequenceDeploy, Position: 17}}},
	{Key: StepAWSDeleteStart, Name: "Starting deletion", Meta: StepMeta{Group: StepGroupLifecycle, Order: 1, Visible: false}, Phase: StepPhaseLifecycle, Placements: []StepPlacement{{Sequence: StepSequenceDelete, Position: 1}}},
	{Key: StepAWSDeleteListenerHTTPS, Name: "Deleting Listener (HTTPS)", Meta: StepMeta{Group: StepGroupEdge, Order: 1, Visible: true}, Phase: StepPhaseDelete, Placements: []StepPlacement{{Sequence: StepSequenceDelete, Position: 2}, {Sequence: StepSequenceDeleteApply, Position: 1}}, Ops: []StepOpTemplate{{Key: "delete_https_listener", Label: "Delete HTTPS listener"}}},
	{Key: StepAWSDeleteListenerHTTP, Name: "Deleting Listener (HTTP)", Meta: StepMeta{Group: StepGroupEdge, Order: 2, Visible: true}, Phase: StepPhaseDelete, Placements: []StepPlacement{{Sequence: StepSequenceDelete, Position: 3}, {Sequence: StepSequenceEdgeDelete, Position: 1}, {Sequence: StepSequenceDeleteApply, Position: 2}}, Ops: []StepOpTemplate{{Key: "delete_http_listener", Label: "Delete HTTP listener"}}},
	{Key: StepAWSDeleteTargetGroup, Name: "Deleting Target Group", Meta: StepMeta{Group: StepGroupEdge, Order: 4, Visible: true}, Phase: StepPhaseDelete, Placements: []StepPlacement{{Sequence: StepSequenceDelete, Position: 4}, {Sequence: StepSequenceEdgeDelete, Position: 4}, {Sequence: StepSequenceDeleteApply, Position: 5}}, Ops: []StepOpTemplate{{Key: "delete_target_group", Label: "Delete target group"}}},
	{Key: StepAWSDeleteALB, Name: "Deleting Load Balancer (may take a few minutes)", Meta: StepMeta{Group: StepGroupEdge, Order: 5, Visible: true}, Phase: StepPhaseDelete, Placements: []StepPlacement{{Sequence: StepSequenceDelete, Position: 5}, {Sequence: StepSequenceEdgeDelete, Position: 3}, {Sequence: StepSequenceDeleteApply, Position: 4}}, Ops: []StepOpTemplate{{Key: "delete_alb", Label: "Delete load balancer"}}},
	{Key: StepAWSDeleteRouteTableAssociationsPrivate, Name: "Disassociate private route tables", Meta: StepMeta{Group: StepGroupEdge, Order: 6, Visible: true}, Phase: StepPhaseDelete, Placements: []StepPlacement{{Sequence: StepSequenceDelete, Position: 6}, {Sequence: StepSequenceEdgeDelete, Position: 5}, {Sequence: StepSequenceDeleteApply, Position: 6}}, Ops: []StepOpTemplate{{Key: "disassociate_private_route_tables", Label: "Disassociate private route tables from subnets"}}},
	{Key: StepAWSDeleteNATGateway, Name: "Delete NAT Gateway (may take a few minutes)", Meta: StepMeta{Group: StepGroupEdge, Order: 7, Visible: true}, Phase: StepPhaseDelete, Placements: []StepPlacement{{Sequence: StepSequenceDelete, Position: 7}, {Sequence: StepSequenceEdgeDelete, Position: 6}, {Sequence: StepSequenceDeleteApply, Position: 7}}, Ops: []StepOpTemplate{{Key: "delete_nat_gateway", Label: "Delete NAT Gateway"},
		{Key: "wait_nat_gateway_deleted", Label: "Wait for NAT Gateway deletion"},
	}},
	{Key: StepAWSReleaseNATEIP, Name: "Release NAT Elastic IP", Meta: StepMeta{Group: StepGroupEdge, Order: 8, Visible: true}, Phase: StepPhaseDelete, Placements: []StepPlacement{{Sequence: StepSequenceDelete, Position: 8}, {Sequence: StepSequenceEdgeDelete, Position: 7}, {Sequence: StepSequenceDeleteApply, Position: 8}}, Ops: []StepOpTemplate{{Key: "release_nat_eip", Label: "Release NAT Elastic IP"}}},
	{Key: StepAWSDeleteRouteTablesPrivate, Name: "Delete private route tables", Meta: StepMeta{Group: StepGroupEdge, Order: 9, Visible: true}, Phase: StepPhaseDelete, Placements: []StepPlacement{{Sequence: StepSequenceDelete, Position: 9}, {Sequence: StepSequenceEdgeDelete, Position: 8}, {Sequence: StepSequenceDeleteApply, Position: 9}}, Ops: []StepOpTemplate{{Key: "delete_private_route_tables", Label: "Delete private route tables"}}},
	{Key: StepAWSDeleteSecurityGroups, Name: "Deleting Security Groups", Meta: StepMeta{Group: StepGroupNetwork, Order: 1, Visible: true}, Phase: StepPhaseDelete, Placements: []StepPlacement{{Sequence: StepSequenceDelete, Position: 10}, {Sequence: StepSequenceEdgeDelete, Position: 9}, {Sequence: StepSequenceDeleteApply, Position: 10}}, Ops: []StepOpTemplate{{Key: "delete_security_groups", Label: "Delete security groups"}}},
	{Key: StepAWSDeleteRouteTableAssociations, Name: "Deleting Route Table Associations", Meta: StepMeta{Group: StepGroupNetwork, Order: 2, Visible: true}, Phase: StepPhaseDelete, Placements: []StepPlacement{{Sequence: StepSequenceDelete, Position: 11}}, Ops: []StepOpTemplate{{Key: "delete_route_table_associations", Label: "Delete route table associations"}}},
	{Key: StepAWSDeleteRouteTablesPublic, Name: "Deleting Route Tables (public)", Meta: StepMeta{Group: StepGroupNetwork, Order: 3, Visible: true}, Phase: StepPhaseDelete, Placements: []StepPlacement{{Sequence: StepSequenceDelete, Position: 12}, {Sequence: StepSequenceDeleteApply, Position: 11}}, Ops: []StepOpTemplate{{Key: "delete_public_route_tables", Label: "Delete public route tables"}}},
	{Key: StepAWSDeleteSubnetsPrivate, Name: "Deleting Subnets (private)", Meta: StepMeta{Group: StepGroupNetwork, Order: 5, Visible: true}, Phase: StepPhaseDelete, Placements: []StepPlacement{{Sequence: StepSequenceDelete, Position: 13}, {Sequence: StepSequenceDeleteApply, Position: 12}}, Ops: []StepOpTemplate{{Key: "delete_private_subnets", Label: "Delete private subnets"}}},
	{Key: StepAWSDeleteSubnetsPublic, Name: "Deleting Subnets (public)", Meta: StepMeta{Group: StepGroupNetwork, Order: 4, Visible: true}, Phase: StepPhaseDelete, Placements: []StepPlacement{{Sequence: StepSequenceDelete, Position: 14}, {Sequence: StepSequenceDeleteApply, Position: 13}}, Ops: []StepOpTemplate{{Key: "delete_public_subnets", Label: "Delete public subnets"}}},
	{Key: StepAWSDetachDeleteIGW, Name: "Detaching/Deleting Internet Gateway", Meta: StepMeta{Group: StepGroupNetwork, Order: 6, Visible: true}, Phase: StepPhaseDelete, Placements: []StepPlacement{{Sequence: StepSequenceDelete, Position: 15}, {Sequence: StepSequenceDeleteApply, Position: 14}}, Ops: []StepOpTemplate{{Key: "detach_igw", Label: "Detach Internet Gateway"},
		{Key: "delete_igw", Label: "Delete Internet Gateway"},
	}},
	{Key: StepAWSDeleteVPC, Name: "Deleting VPC", Meta: StepMeta{Group: StepGroupNetwork, Order: 7, Visible: true}, Phase: StepPhaseDelete, Placements: []StepPlacement{{Sequence: StepSequenceDelete, Position: 16}, {Sequence: StepSequenceDeleteApply, Position: 15}}, Ops: []StepOpTemplate{{Key: "delete_vpc", Label: "Delete VPC"}}},
	{Key: StepAWSDeleteComplete, Name: "Deletion complete", Meta: StepMeta{Group: StepGroupLifecycle, Order: 999, Visible: false}, Phase: StepPhaseLifecycle, Placements: []StepPlacement{{Sequence: StepSequenceDelete, Position: 17}}},
	{Key: StepAWSDeleteEdgeWAF, Name: "Remove WAF from load balancer", Meta: StepMeta{Group: StepGroupEdge, Order: 3, Visible: true}, Phase: StepPhaseDelete, Placements: []StepPlacement{{Sequence: StepSequenceEdgeDelete, Position: 2}, {Sequence: StepSequenceDeleteApply, Position: 3}}, Ops: []StepOpTemplate{{Key: "delete_edge_waf", Label: "Remove WAF from load balancer"}}},
	{Key: StepAWSCreateSubnetsPrivate, Name: "", Meta: StepMeta{Group: StepGroupNetwork, Order: 4, Visible: true}, Phase: StepPhaseReserved, Sequences: StepSequenceReserved, Ops: []StepOpTemplate{{Key: "create_private_subnets", Label: "Creating private subnets"}}},
	{Key: StepAWSCreateTargetGroup, Name: "Create target group", Meta: StepMeta{Group: StepGroupEdge, Order: 7, Visible: true}, Phase: StepPhaseReserved, Sequences: StepSequenceReserved, Ops: []StepOpTemplate{{Key: "create_target_group", Label: "Create target group"}}},
	{Key: StepAWSCreateListenerHTTPS, Name: "Create Listener (HTTPS)", Meta: StepMeta{Group: StepGroupEdge, Order: 4, Visible: true}, Phase: StepPhaseReserved, Sequences: StepSequenceReserved, Ops: []StepOpTemplate{{Key: "create_https_listener", Label: "Creating HTTPS listener"}}},
	{Key: StepAWSConfigureListenerRules, Name: "", Meta: StepMeta{Group: StepGroupEdge, Order: 5, Visible: true}, Phase: StepPhaseReserved, Sequences: StepSequenceReserved, Ops: []StepOpTemplate{{Key: "configure_listener_rules", Label: "Configure listener rules"}}},
	{Key: StepAWSRollbackStart, Name: "Rolling back created resources", Meta: StepMeta{Group: StepGroupRollback, Order: 1, Visible: false}, Phase: StepPhaseReserved, Sequences: StepSequenceReserved},
	{Key: StepAWSRollbackEdge, Name: "Rolling back edge resources", Meta: StepMeta{Group: StepGroupRollback, Order: 2, Visible: true}, Phase: StepPhaseReserved, Sequences: StepSequenceReserved, Ops: []StepOpTemplate{{Key: "rollback_edge_resources", Label: "Rollback edge resources"}}},
	{Key: StepAWSRollbackStaging, Name: "Rolling back staging resources", Meta: StepMeta{Group: StepGroupRollback, Order: 3, Visible: true}, Phase: StepPhaseReserved, Sequences: StepSequenceReserved, Ops: []StepOpTemplate{{Key: "rollback_staging_resources", Label: "Rollback staging resources"}}},
	{Key: StepAWSRollbackNetwork, Name: "Rolling back network resources", Meta: StepMeta{Group: StepGroupRollback, Order: 4, Visible: true}, Phase: StepPhaseReserved, Sequences: StepSequenceReserved, Ops: []StepOpTemplate{{Key: "rollback_network_resources", Label: "Rollback network resources"}}},
	{Key: StepAWSRollbackComplete, Name: "Rollback complete", Meta: StepMeta{Group: StepGroupRollback, Order: 999, Visible: false}, Phase: StepPhaseReserved, Sequences: StepSequenceReserved},
})

var (
	AWSDeployStepOrder            = NetworkSteps.Order(StepSequenceDeploy)
	AWSDeleteStepOrder            = NetworkSteps.Order(StepSequenceDelete)
	AWSNetworkFoundationStepOrder = NetworkSteps.Order(StepSequenceFoundation)
	AWSNetworkEdgeStepOrder       = NetworkSteps.Order(StepSequenceEdge)
	AWSNetworkEdgeDeleteStepOrder = NetworkSteps.Order(StepSequenceEdgeDelete)
	StepDisplayName               = NetworkSteps.Labels(false)
	StepMetadata                  = NetworkSteps.Metadata()
	StepOpTemplates               = NetworkSteps.OpTemplates()
)

// --------------------
// Resource Keys
// --------------------
//
// Stable keys for JournalResource entries in the network deploy journal Resources map.
// These are the canonical identifiers used to read/write resource breadcrumbs.
// Treat these as a schema; rename with care.

const (
	// Network
	ResourceKeyVPC           = "aws.network.vpc"
	ResourceKeyIGW           = "aws.network.igw"
	ResourceKeySubnetPublic  = "aws.network.subnet.public"  // indexed: .0, .1, ...
	ResourceKeySubnetPrivate = "aws.network.subnet.private" // indexed: .0, .1, ...
	ResourceKeyRouteTable    = "aws.network.route_table.public"
	ResourceKeySecGroupALB   = "aws.network.sg.alb"
	ResourceKeySecGroupBase  = "aws.network.sg.base"

	// Edge
	ResourceKeyNATEIP            = "aws.edge.egress.nat_eip"         // indexed: .0, .1, ...
	ResourceKeyNATGateway        = "aws.edge.egress.nat_gateway"     // indexed: .0, .1, ...
	ResourceKeyRouteTablePrivate = "aws.network.route_table.private" // indexed: .0, .1, ...
	ResourceKeyALB               = "aws.edge.alb"
	ResourceKeyTargetGroup       = "aws.edge.target_group"
	ResourceKeyListenerHTTP      = "aws.edge.listener.http"
	ResourceKeyListenerHTTPS     = "aws.edge.listener.https"
	ResourceKeyEdgeWAF           = "aws.edge.waf"

	// Staging
	ResourceKeyStagingBucket = "aws.staging.bucket"
)

// ResourceKeyNATEIPAt returns the indexed journal key for a NAT Elastic IP.
func ResourceKeyNATEIPAt(i int) string {
	return fmt.Sprintf("%s.%d", ResourceKeyNATEIP, i)
}

// ResourceKeyNATGatewayAt returns the indexed journal key for a NAT Gateway.
func ResourceKeyNATGatewayAt(i int) string {
	return fmt.Sprintf("%s.%d", ResourceKeyNATGateway, i)
}

// ResourceKeyRouteTablePrivateAt returns the indexed journal key for a private route table.
func ResourceKeyRouteTablePrivateAt(i int) string {
	return fmt.Sprintf("%s.%d", ResourceKeyRouteTablePrivate, i)
}
