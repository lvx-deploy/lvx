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
	"context"
	"fmt"
	"lvx-deploy/internal/types/state"
	"time"

	"lvx-deploy/internal/deploy/deployment"
	awstags "lvx-deploy/internal/deploy/providers/aws/tags"
	"lvx-deploy/internal/deploy/steprunner"
	"lvx-deploy/internal/types"
	"lvx-deploy/internal/types/plan"
)

// Provider interface allows us to access AWS SDK clients without circular imports.
type Provider interface {
	ProjectID() string
	Region() string
}

// Deployer orchestrates AWS network deployment.
type Deployer struct {
	clientFactory  ClientFactory
	clientSet      *Clients
	clientRegion   string
	operation      string
	provider       Provider
	network        types.Network
	state          *NetworkDeploymentState
	deployStepsFn  func() []deployStep
	auditNetworkFn func(context.Context) (*AuditResult, error)
	stepObserver   deployment.NetworkDeployStepObserver
}

type deployStep struct {
	key  string
	name string
	fn   func(context.Context) error
}

// NetworkDeploymentState tracks AWS resources created during network deployment.
type NetworkDeploymentState struct {
	VPCId                      string
	VPCCIDR                    string
	InternetGatewayId          string
	ManagedInternetGatewayIds  []string
	AvailabilityZones          []string
	PublicSubnetIds            []string
	PublicSubnetCIDRs          []string
	PrivateSubnetIds           []string
	PrivateSubnetCIDRs         []string
	PublicRouteTableId         string
	PrivateRouteTableIds       []string
	NatEIPAllocationIds        []string
	NatGatewayIds              []string
	BaseSGId                   string
	ALBSGId                    string
	ManagedSecurityGroupIds    []string
	LoadBalancerArn            string
	LoadBalancerName           string
	LoadBalancerDNS            string
	TargetGroupArn             string
	ListenerArn                string
	ListenerHTTPSArn           string
	WebACLArn                  string
	EdgeWAFAssociated          bool
	EdgeWAFRateLimitPerFiveMin int
	EdgeWAFChatBodySizePolicy  string
	AccountID                  string
}

// NewDeployer creates a new AWS network deployer.
func NewDeployer(provider Provider, network types.Network, factory ClientFactory) *Deployer {
	return &Deployer{
		provider:      provider,
		clientFactory: factory,
		network:       network,
		state:         &NetworkDeploymentState{},
	}
}

// Deploy creates all AWS infrastructure for the network (foundation + edge).
func (d *Deployer) Deploy(ctx context.Context) (*deployment.NetworkDeployment, error) {
	d.operation = "DEPLOY"
	deployment, err := d.DeployFoundation(ctx)
	if err != nil {
		return nil, err
	}
	return d.DeployEdge(ctx, deployment)
}

// DeployFoundation creates VPC, subnets, and public routing (worker-ready).
func (d *Deployer) DeployFoundation(ctx context.Context) (*deployment.NetworkDeployment, error) {
	d.operation = string(d.network.Plan.Foundation.OnDeploy)
	if d.operation == "" {
		d.operation = "DEPLOY"
	}
	if err := d.runCreateSteps(ctx, d.foundationSteps()); err != nil {
		return nil, err
	}
	return d.buildDeployment(), nil
}

// FoundationRepairNeeded reports whether foundation create steps must run to restore
// worker-ready public routing, even when network state is already FOUNDATION_READY.
func (d *Deployer) FoundationRepairNeeded(ctx context.Context) (bool, error) {
	result, err := d.auditNetwork(ctx)
	if err != nil {
		return false, err
	}
	if result == nil {
		return true, nil
	}
	return foundationStepsRepairNeeded(result.StepReadiness), nil
}

// DeployEdge creates security groups, NAT, ALB, and listener (service-ready).
func (d *Deployer) DeployEdge(ctx context.Context, existing *deployment.NetworkDeployment) (*deployment.NetworkDeployment, error) {
	d.operation = string(d.network.Plan.Edge.OnDeploy)
	if d.operation == "" {
		d.operation = "DEPLOY"
	}
	d.hydrateStateFromDeployment(existing)

	auditResult, err := d.auditNetwork(ctx)
	if err != nil {
		return nil, fmt.Errorf("failed to audit network state before edge deploy: %w", err)
	}
	if d.needsNATTopologyReconcile(auditResult) {
		if err := d.reconcileNATTopology(ctx); err != nil {
			return nil, err
		}
	}

	if err := d.runCreateSteps(ctx, d.edgeSteps()); err != nil {
		return nil, err
	}
	return d.buildDeployment(), nil
}

func (d *Deployer) runCreateSteps(ctx context.Context, steps []deployStep) error {
	auditResult, err := d.auditNetwork(ctx)
	if err != nil {
		return fmt.Errorf("failed to audit network state before deploy: %w", err)
	}

	for _, step := range steps {
		if err := validateNetworkBinding(step.key, step.fn, auditResult); err != nil {
			return err
		}
	}
	for _, step := range steps {
		_, err := steprunner.Run(ctx, steprunner.Step{Key: step.key, Name: step.name, Execute: step.fn}, steprunner.Options{
			Ready: stepSatisfiedByAudit(auditResult, step.key), SkipReason: deployment.StepSkipReasonAlreadyExists, Observe: d.emitStepEvent,
			BeforeRun: func(ctx context.Context) error {
				for _, label := range networkCreateSubstepStartLabels(step.key) {
					if err := d.emitStepEvent(ctx, step.key, label, state.StatusRunning, "", ""); err != nil {
						return fmt.Errorf("failed to emit running substep event for %s: %w", step.key, err)
					}
				}
				return nil
			},
		})
		if err != nil {
			return err
		}
	}

	return nil
}

// SnapshotDeployment returns the deployer's current in-memory AWS-validated resource snapshot.
func (d *Deployer) SnapshotDeployment() *deployment.NetworkDeployment {
	return d.buildDeployment()
}

func (d *Deployer) buildDeployment() *deployment.NetworkDeployment {
	region := d.provider.Region()
	resources := map[string]string{
		"vpc_id":              d.state.VPCId,
		"internet_gateway_id": d.state.InternetGatewayId,
		"load_balancer_arn":   d.state.LoadBalancerArn,
		"load_balancer_name":  d.state.LoadBalancerName,
		"target_group_arn":    d.state.TargetGroupArn,
		"base_sg_id":          d.state.BaseSGId,
		"alb_sg_id":           d.state.ALBSGId,
		"web_acl_arn":         d.state.WebACLArn,
	}
	for i, id := range d.state.NatEIPAllocationIds {
		resources[fmt.Sprintf("nat_eip_allocation_id.%d", i)] = id
	}
	for i, id := range d.state.NatGatewayIds {
		resources[fmt.Sprintf("nat_gateway_id.%d", i)] = id
	}
	for i, id := range d.state.PrivateRouteTableIds {
		resources[fmt.Sprintf("private_route_table_id.%d", i)] = id
	}
	return &deployment.NetworkDeployment{
		Provider:                   "aws",
		Region:                     region,
		Resources:                  resources,
		LoadBalancerURL:            d.state.LoadBalancerDNS,
		AvailabilityZones:          append([]string(nil), d.state.AvailabilityZones...),
		VPCCIDR:                    d.state.VPCCIDR,
		PublicSubnetIDs:            append([]string(nil), d.state.PublicSubnetIds...),
		PublicSubnetCIDRs:          append([]string(nil), d.state.PublicSubnetCIDRs...),
		PrivateSubnetIDs:           append([]string(nil), d.state.PrivateSubnetIds...),
		PrivateSubnetCIDRs:         append([]string(nil), d.state.PrivateSubnetCIDRs...),
		PublicRouteTableID:         d.state.PublicRouteTableId,
		ListenerARN:                d.state.ListenerArn,
		ListenerHTTPSARN:           d.state.ListenerHTTPSArn,
		WebACLARN:                  d.state.WebACLArn,
		EdgeWAFAssociated:          d.state.EdgeWAFAssociated,
		EdgeWAFRateLimitPerFiveMin: d.state.EdgeWAFRateLimitPerFiveMin,
		EdgeWAFChatBodySizePolicy:  d.state.EdgeWAFChatBodySizePolicy,
		AccountID:                  d.state.AccountID,
		CreatedAt:                  time.Now().Format(time.RFC3339),
		UpdatedAt:                  time.Now().Format(time.RFC3339),
	}
}

func (d *Deployer) auditNetwork(ctx context.Context) (*AuditResult, error) {
	if d.auditNetworkFn != nil {
		return d.auditNetworkFn(ctx)
	}

	return d.AuditNetwork(ctx)
}

func stepSatisfiedByAudit(result *AuditResult, stepKey string) bool {
	if result == nil || result.StepReadiness == nil {
		return false
	}

	return result.StepReadiness[stepKey]
}

func (d *Deployer) SetDeployStepObserver(observer deployment.NetworkDeployStepObserver) {
	d.stepObserver = observer
}

func (d *Deployer) emitStepEvent(ctx context.Context, stepKey string, stepName string, status state.Status, message, errMsg string) error {
	if d.stepObserver == nil {
		return nil
	}

	componentID := ""
	if d.provider != nil {
		componentID = d.provider.ProjectID()
	}
	return d.stepObserver(ctx, deployment.StepEvent{
		Component: "network", ComponentID: componentID, Operation: d.operation,
		StepKey:   stepKey,
		StepName:  stepName,
		Status:    status,
		Message:   message,
		Error:     errMsg,
		Timestamp: time.Now().UTC().Format(time.RFC3339),
	})
}

func (d *Deployer) deploySteps() []deployStep {
	if d.deployStepsFn != nil {
		return d.deployStepsFn()
	}
	return append(d.foundationSteps(), d.edgeSteps()...)
}

func (d *Deployer) foundationSteps() []deployStep {
	bindings := map[string]func(context.Context) error{
		types.StepAWSCreateVPC:               d.createVPC,
		types.StepAWSCreateIGW:               d.createInternetGateway,
		types.StepAWSCreateSubnetsPublic:     d.createSubnets,
		types.StepAWSCreateRouteTablesPublic: d.configureRouteTables,
	}
	var steps []deployStep
	for _, descriptor := range types.NetworkSteps.Steps(types.StepSequenceFoundationApply) {
		steps = append(steps, deployStep{key: descriptor.Key, name: descriptor.Name, fn: bindings[descriptor.Key]})
	}
	return steps
}

func (d *Deployer) edgeSteps() []deployStep {
	bindings := map[string]func(context.Context) error{
		types.StepAWSCreateSecurityGroups:     d.createSecurityGroups,
		types.StepAWSCreateNATEIP:             d.createNATEIP,
		types.StepAWSCreateNATGateway:         d.createNATGateway,
		types.StepAWSCreateRouteTablesPrivate: d.createPrivateRouteTable,
		types.StepAWSAttachNATRoutesPrivate:   d.attachNATRoutesPrivate,
		types.StepAWSAssociateRoutesPrivate:   d.associateRoutesPrivate,
		types.StepAWSCreateALB:                d.createLoadBalancer,
		types.StepAWSCreateListenerHTTP:       d.createListener,
		types.StepAWSReconcileEdgeWAF:         d.reconcileEdgeWAF,
	}
	var steps []deployStep
	for _, descriptor := range types.NetworkSteps.Steps(types.StepSequenceEdgeApply) {
		steps = append(steps, deployStep{key: descriptor.Key, name: descriptor.Name, fn: bindings[descriptor.Key]})
	}
	return steps
}

func networkCreateSubstepStartLabels(stepKey string) []string {
	switch stepKey {
	case types.StepAWSCreateVPC:
		return []string{"Create VPC"}
	case types.StepAWSCreateIGW:
		return []string{"Create Internet Gateway", "Attach Internet Gateway to VPC"}
	case types.StepAWSCreateSubnetsPublic:
		return []string{"Create public subnets"}
	case types.StepAWSCreateRouteTablesPublic:
		return []string{"Create public route tables", "Create Internet Gateway routes", "Associate route tables to subnets"}
	case types.StepAWSCreateSecurityGroups:
		return []string{"Create security groups", "Configure ingress rules", "Configure egress rules"}
	case types.StepAWSCreateNATEIP:
		return []string{"Allocate Elastic IP for NAT"}
	case types.StepAWSCreateNATGateway:
		return []string{"Create NAT Gateway", "Wait for NAT Gateway to become available (may take a few minutes)"}
	case types.StepAWSCreateRouteTablesPrivate:
		return []string{"Create private route table"}
	case types.StepAWSAttachNATRoutesPrivate:
		return []string{"Create NAT routes in private route table"}
	case types.StepAWSAssociateRoutesPrivate:
		return []string{"Associate private route table to subnets"}
	case types.StepAWSCreateALB:
		return []string{"Create load balancer", "Wait for load balancer to become active"}
	case types.StepAWSCreateTargetGroup:
		return []string{"Create target group"}
	case types.StepAWSCreateListenerHTTP:
		return []string{"Create HTTP listener"}
	case types.StepAWSReconcileEdgeWAF:
		return []string{"Configure WAF on load balancer"}
	default:
		return nil
	}
}

// DeleteEdge removes ALB, listener, target group, and network security groups while
// preserving VPC foundation resources.
func (d *Deployer) DeleteEdge(ctx context.Context, deployment *deployment.NetworkDeployment) error {
	d.operation = "DELETE"
	auditResult, err := d.AuditDeleteNetwork(ctx, deployment)
	if err != nil {
		return err
	}
	return d.runDeleteSteps(ctx, d.stepsFromOrder(types.AWSNetworkEdgeDeleteStepOrder), auditResult)
}

// Delete removes all AWS resources associated with the network.
func (d *Deployer) Delete(ctx context.Context, deployment *deployment.NetworkDeployment) error {
	d.operation = "DELETE"
	auditResult, err := d.AuditDeleteNetwork(ctx, deployment)
	if err != nil {
		return err
	}
	return d.runDeleteSteps(ctx, d.deleteSteps(), auditResult)
}

func (d *Deployer) runDeleteSteps(ctx context.Context, steps []deleteStep, auditResult *AuditResult) error {
	for _, step := range steps {
		if err := validateNetworkBinding(step.Key, step.Fn, auditResult); err != nil {
			return err
		}
	}
	for _, step := range steps {
		_, err := steprunner.Run(ctx, steprunner.Step{Key: step.Key, Name: step.Name, Execute: step.Fn, WrapError: func(err error) error { return err }}, steprunner.Options{
			Ready: stepSatisfiedByAudit(auditResult, step.Key), SkipReason: deployment.StepSkipReasonAlreadyRemoved, Observe: d.emitStepEvent,
		})
		if err != nil {
			return err
		}
	}

	return nil
}

type deleteStep struct {
	Key  string
	Name string
	Fn   func(context.Context) error
}

func (d *Deployer) deleteSteps() []deleteStep {
	return d.stepsFromOrder(types.NetworkSteps.Order(types.StepSequenceDeleteApply))
}

func (d *Deployer) stepsFromOrder(order []string) []deleteStep {
	steps := make([]deleteStep, 0, len(order))
	for _, stepKey := range order {
		steps = append(steps, deleteStep{
			Key:  stepKey,
			Name: deleteStepName(stepKey),
			Fn:   d.deleteStepFunction(stepKey),
		})
	}
	return steps
}

func deleteStepName(stepKey string) string {
	if display, ok := types.StepDisplayName[stepKey]; ok && display != "" {
		return display
	}

	return stepKey
}

func (d *Deployer) deleteStepFunction(stepKey string) func(context.Context) error {
	switch stepKey {
	case types.StepAWSDeleteListenerHTTPS:
		return d.deleteHTTPSListener
	case types.StepAWSDeleteListenerHTTP:
		return d.deleteListener
	case types.StepAWSDeleteEdgeWAF:
		return d.deleteEdgeWAF
	case types.StepAWSDeleteALB:
		return d.deleteLoadBalancer
	case types.StepAWSDeleteTargetGroup:
		return d.deleteTargetGroup
	case types.StepAWSDeleteRouteTableAssociationsPrivate:
		return d.deletePrivateRouteTableAssociations
	case types.StepAWSDeleteNATGateway:
		return d.deleteNATGateway
	case types.StepAWSReleaseNATEIP:
		return d.releaseNATEIP
	case types.StepAWSDeleteRouteTablesPrivate:
		return d.deletePrivateRouteTable
	case types.StepAWSDeleteSecurityGroups:
		return d.deleteSecurityGroups
	case types.StepAWSDeleteRouteTablesPublic:
		return d.deleteRouteTables
	case types.StepAWSDeleteSubnetsPrivate:
		return d.deletePrivateSubnets
	case types.StepAWSDeleteSubnetsPublic:
		return d.deletePublicSubnets
	case types.StepAWSDetachDeleteIGW:
		return d.detachAndDeleteInternetGateway
	case types.StepAWSDeleteVPC:
		return d.deleteVPC
	default:
		return nil
	}
}

// getVPCCIDR returns the VPC CIDR block to use.
func (d *Deployer) getVPCCIDR() string {
	if d.network.Plan.Foundation.CIDR != "" {
		return d.network.Plan.Foundation.CIDR
	}
	return plan.DefaultNetworkCIDR
}

// getAZCount returns the number of availability zones to use.
func (d *Deployer) getAZCount() int {
	if d.network.Plan.Foundation.ZoneCount > 0 {
		return d.network.Plan.Foundation.ZoneCount
	}
	return plan.DefaultNetworkZoneCount
}

// isPublicExposure returns true if the network is publicly accessible.
func (d *Deployer) isPublicExposure() bool {
	return true
}

func (d *Deployer) lvxTagMap(resource string, linkedIDs map[string]string) map[string]string {
	return awstags.BuildLvxTagMap(awstags.Context{
		ProjectID:   d.provider.ProjectID(),
		Component:   "network",
		ComponentID: d.provider.ProjectID(),
		LinkedIDs:   linkedIDs,
		Resource:    resource,
	})
}

func validateNetworkBinding(key string, execute func(context.Context) error, audit *AuditResult) error {
	if execute == nil {
		return fmt.Errorf("missing execute binding for network step %s", key)
	}
	if audit == nil {
		return fmt.Errorf("missing readiness binding for network step %s", key)
	}
	if _, ok := audit.StepReadiness[key]; !ok {
		return fmt.Errorf("missing readiness binding for network step %s", key)
	}
	return nil
}
