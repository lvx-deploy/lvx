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

package deploy

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"lvx-deploy/internal/deploy/deployment"
	"lvx-deploy/internal/repository"
	"lvx-deploy/internal/types"
	"lvx-deploy/internal/types/state"
)

func (o *Orchestrator) updateNetworkStateAfterDeploy(network *types.Network, deployment *NetworkDeployment) {
	observedNetwork := o.observedRuntimeNetwork()
	if o.Project.Network == nil {
		o.Project.Network = &types.Network{}
	}
	o.Project.Network.Plan.Edge.OnDeploy = ""
	o.recordDesiredNetwork()

	prior := networkJournal(observedNetwork)
	journal := successJournalFromPrior(
		prior,
		deployment.CreatedAt,
		state.OperationCreate,
		types.StepAWSDeployComplete,
		deployment.UpdatedAt,
		mapJournalResourcesFromDeployment(deployment, types.StepAWSDeployComplete, state.ResourceStatusPresent, ""),
		string(types.NetworkStatusReady),
		priorJournalAttemptOnly,
	)

	if observedNetwork == nil {
		observedNetwork = &types.Network{}
	}
	observedNetwork.State.Region = deployment.Region
	observedNetwork.State.Status = types.NetworkStatusReady

	if deployment.Provider == "aws" {
		prev := observedNetwork.State.AWS
		planCIDR := ""
		if o.Project != nil && o.Project.Network != nil {
			planCIDR = o.Project.Network.Plan.FoundationCIDR()
		}
		observedNetwork.State.AWS = mergeNetworkStateAWS(prev, networkStateFromDeployment(deployment), planCIDR)
	}
	observedNetwork.State.SetAWSDeployJournal(journal)
	o.commitObservedNetwork(observedNetwork)
	o.refreshNetworkView()
}

func (o *Orchestrator) updateNetworkStateAfterFoundationDeploy(network *types.Network, deployment *NetworkDeployment) {
	observedNetwork := o.observedRuntimeNetwork()
	if observedNetwork == nil {
		observedNetwork = &types.Network{}
	}
	if o.Project.Network == nil {
		o.Project.Network = &types.Network{}
	}

	foundationCompleteStep := types.StepAWSAssociateRoutesPublic
	attempt := 1
	startedAt := deployment.CreatedAt
	if journal := networkJournal(observedNetwork); journal != nil {
		if journal.Attempt > 0 {
			attempt = journal.Attempt
		}
		if journal.StartedAt != "" {
			startedAt = journal.StartedAt
		}
	}

	now := deployment.UpdatedAt
	edgeDesired := o.Project.Network != nil && o.Project.Network.Plan.EdgeDesired()
	// Capture before merge/journal rewrite: foundation repair must not demote a
	// completed edge back to FOUNDATION_READY / wipe edge journal resources.
	edgeAlreadyComplete := types.NetworkEdgeComplete(observedNetwork) || types.NetworkEdgeComplete(network)
	prevJournal := networkJournal(observedNetwork)

	var journal *state.AWSDeployJournal
	switch {
	case edgeDesired && edgeAlreadyComplete:
		journal = journalAfterFoundationRepairWithEdge(prevJournal, deployment, attempt, startedAt, now)
	case !edgeDesired:
		journal = completedNetworkCreateJournal(attempt, startedAt, now, deployment)
	default:
		journal = &state.AWSDeployJournal{
			Version:     1,
			Operation:   state.OperationCreate,
			Attempt:     attempt,
			Status:      state.StatusRunning,
			CurrentStep: foundationCompleteStep,
			StartedAt:   startedAt,
			UpdatedAt:   now,
			Steps: map[string]state.Step{
				foundationCompleteStep: {
					Status:      state.StatusSuccess,
					CompletedAt: now,
				},
			},
			Resources: mapJournalResourcesFromDeployment(deployment, foundationCompleteStep, state.ResourceStatusPresent, ""),
		}
	}

	observedNetwork.State.Region = deployment.Region
	if edgeDesired && edgeAlreadyComplete {
		observedNetwork.State.Status = types.NetworkStatusReady
	} else {
		observedNetwork.State.Status = types.NetworkStatusFoundationReady
	}
	if o.Project.Network != nil {
		o.Project.Network.Plan.Foundation.OnDeploy = ""
		o.Project.Network.Plan.Foundation.Enabled = true
		o.recordDesiredNetwork()
	}

	if deployment.Provider == "aws" {
		prevVPC := networkFoundationVPCID(observedNetwork)
		prev := observedNetwork.State.AWS
		planCIDR := ""
		if o.Project != nil && o.Project.Network != nil {
			planCIDR = o.Project.Network.Plan.FoundationCIDR()
		}
		merged := mergeNetworkStateAWS(prev, networkStateFromDeployment(deployment), planCIDR)
		// Foundation-only deployments omit edge; keep prior edge when already complete.
		if merged != nil && merged.Edge == nil && prev != nil && prev.Edge != nil && edgeAlreadyComplete {
			merged.Edge = prev.Edge
		}
		observedNetwork.State.AWS = merged
		if networkFoundationVPCChanged(prevVPC, networkFoundationVPCID(observedNetwork)) {
			o.invalidateVPCScopedWorkerState()
		}
		if observedNetwork != nil {
			types.MarkFoundationNodesReady(observedNetwork)
		}
	}
	if journal != nil && journal.Status == state.StatusSuccess {
		journal = finalizeCreateCompleteJournal(
			journal,
			string(observedNetwork.State.Status),
			state.OperationCreate,
			types.StepAWSDeployComplete,
			types.StepAWSDeployComplete,
			state.StatusSuccess,
		)
	}
	observedNetwork.State.SetAWSDeployJournal(journal)
	o.commitObservedNetwork(observedNetwork)
	o.refreshNetworkView()
}

// journalAfterFoundationRepairWithEdge keeps prior edge journal resources and
// marks the network journal successful so status can stay READY.
func journalAfterFoundationRepairWithEdge(
	prev *state.AWSDeployJournal,
	deployment *NetworkDeployment,
	attempt int,
	startedAt, now string,
) *state.AWSDeployJournal {
	resources := map[string]state.AWSDeployResource{}
	if prev != nil {
		for k, v := range prev.Resources {
			resources[k] = v
		}
	}
	for k, v := range mapJournalResourcesFromDeployment(deployment, types.StepAWSDeployComplete, state.ResourceStatusPresent, "") {
		resources[k] = v
	}

	steps := map[string]state.Step{}
	if prev != nil {
		for k, v := range prev.Steps {
			steps[k] = v
		}
	}
	steps[types.StepAWSAssociateRoutesPublic] = state.Step{
		Status:      state.StatusSuccess,
		CompletedAt: now,
	}
	steps[types.StepAWSDeployComplete] = state.Step{
		Status:      state.StatusSuccess,
		CompletedAt: now,
	}

	if startedAt == "" && prev != nil {
		startedAt = prev.StartedAt
	}
	if startedAt == "" {
		startedAt = now
	}

	return &state.AWSDeployJournal{
		Version:     1,
		Operation:   state.OperationCreate,
		Attempt:     attempt,
		Status:      state.StatusSuccess,
		CurrentStep: types.StepAWSDeployComplete,
		StartedAt:   startedAt,
		UpdatedAt:   now,
		CompletedAt: now,
		Steps:       steps,
		Resources:   resources,
	}
}

func networkDeploymentSnapshot(deployer NetworkDeployer) *NetworkDeployment {
	if snap, ok := deployer.(NetworkDeploymentSnapshotter); ok {
		return snap.SnapshotDeployment()
	}
	return nil
}

func serviceDeploymentSnapshot(deployer ServiceDeployer) *ServiceDeployment {
	if snap, ok := deployer.(ServiceDeploymentSnapshotter); ok {
		return snap.SnapshotDeployment()
	}
	return nil
}

func endpointDeploymentSnapshot(deployer EndpointDeployer) *EndpointDeployment {
	if snap, ok := deployer.(EndpointDeploymentSnapshotter); ok {
		return snap.SnapshotDeployment()
	}
	return nil
}

func coalesceServiceDeployment(primary, fallback *ServiceDeployment) *ServiceDeployment {
	if primary != nil {
		return primary
	}
	return fallback
}

func coalesceEndpointDeployment(primary, fallback *EndpointDeployment) *EndpointDeployment {
	if primary != nil {
		return primary
	}
	return fallback
}

func (o *Orchestrator) beginNetworkEdgeDeleteJournal(network *types.Network) {
	observedNetwork := o.observedRuntimeNetwork()
	if observedNetwork == nil {
		if network != nil {
			copied := networkProviderSnapshot(*network)
			observedNetwork = &copied
		} else {
			observedNetwork = &types.Network{}
		}
	}
	net := observedNetwork
	now := time.Now().UTC().Format(time.RFC3339)
	startStep := types.AWSNetworkEdgeDeleteStepOrder[0]

	journal := networkJournal(net)
	if journal == nil {
		journal = &state.AWSDeployJournal{
			Version:   1,
			Resources: map[string]state.AWSDeployResource{},
			Steps:     map[string]state.Step{},
		}
	}
	if journal.Resources == nil {
		journal.Resources = map[string]state.AWSDeployResource{}
	}
	if journal.Steps == nil {
		journal.Steps = map[string]state.Step{}
	}
	if journal.Attempt <= 0 {
		journal.Attempt = 1
	}
	if journal.StartedAt == "" {
		journal.StartedAt = now
	}

	journal.Operation = state.OperationDelete
	journal.Status = state.StatusRunning
	journal.CurrentStep = startStep
	journal.Error = ""
	journal.UpdatedAt = now
	if _, ok := journal.Steps[startStep]; !ok {
		journal.Steps[startStep] = o.journal.newStep(startStep, now)
	}

	setNetworkJournal(net, journal)
	o.commitObservedNetwork(observedNetwork)
	o.refreshNetworkView()
}

func (o *Orchestrator) updateNetworkStateAfterEdgeDeleteFailure(network *types.Network, cause error) {
	observedNetwork := o.observedRuntimeNetwork()
	now := time.Now().UTC().Format(time.RFC3339)
	errMsg := "delete failed"
	failedAt := types.StepAWSDeleteSecurityGroups
	if len(types.AWSNetworkEdgeDeleteStepOrder) > 0 {
		failedAt = types.AWSNetworkEdgeDeleteStepOrder[0]
	}

	if cause != nil {
		errMsg = cause.Error()
		var stepErr *StepError
		if errors.As(cause, &stepErr) && stepErr != nil && stepErr.StepKey != "" {
			failedAt = stepErr.StepKey
		}
	}

	if observedNetwork == nil {
		if network != nil {
			copied := networkProviderSnapshot(*network)
			observedNetwork = &copied
		} else {
			observedNetwork = &types.Network{}
		}
	}
	net := observedNetwork

	journal := networkJournal(net)
	if journal == nil {
		o.commitObservedNetwork(observedNetwork)
		o.updateNetworkStateAfterDeleteFailure(network, cause, o.networkDeploymentFromState(net))
		return
	}

	journal.Operation = state.OperationDelete
	journal.Status = state.StatusFailed
	journal.Error = errMsg
	journal.CurrentStep = failedAt
	journal.UpdatedAt = now
	if journal.Steps == nil {
		journal.Steps = map[string]state.Step{}
	}

	step, ok := journal.Steps[failedAt]
	if !ok {
		step = o.journal.newStep(failedAt, now)
	}
	step.Status = state.StatusFailed
	step.Error = errMsg
	step.CompletedAt = now
	step.UpdatedAt = now
	journal.Steps[failedAt] = step

	setNetworkJournal(net, journal)
	o.commitObservedNetwork(observedNetwork)
	o.refreshNetworkView()
}

func (o *Orchestrator) updateNetworkStateAfterDeployFailure(network *types.Network, cause error, snapshot *NetworkDeployment) {
	observedNetwork := o.observedRuntimeNetwork()
	now := time.Now().UTC().Format(time.RFC3339)
	errMsg := "deploy failed"
	failedAt := types.StepAWSDeployStart

	if cause != nil {
		errMsg = cause.Error()
		var stepErr *StepError
		if errors.As(cause, &stepErr) && stepErr != nil && stepErr.StepKey != "" {
			failedAt = stepErr.StepKey
		}
	}

	if observedNetwork == nil {
		observedNetwork = &types.Network{}
	}

	attempt := 1
	startedAt := now
	if journal := networkJournal(observedNetwork); journal != nil {
		if journal.Operation == state.OperationCreate && journal.Status == state.StatusRunning {
			if journal.Attempt > 0 {
				attempt = journal.Attempt
			}
			if journal.StartedAt != "" {
				startedAt = journal.StartedAt
			}
		} else if journal.Attempt > 0 {
			attempt = journal.Attempt + 1
		}
	}

	setNetworkJournal(observedNetwork, &state.AWSDeployJournal{
		Version:     1,
		Operation:   state.OperationCreate,
		Attempt:     attempt,
		Status:      state.StatusFailed,
		CurrentStep: failedAt,
		StartedAt:   startedAt,
		UpdatedAt:   now,
		Error:       errMsg,
		Steps: map[string]state.Step{
			failedAt: {
				Status:      state.StatusFailed,
				CompletedAt: now,
				Error:       errMsg,
			},
		},
		Resources: mapJournalResourcesFromDeployment(networkFailureJournalDeployment(o, snapshot), failedAt, state.ResourceStatusPresent, ""),
	})
	o.commitObservedNetwork(observedNetwork)
	o.refreshNetworkView()
}

func networkFailureJournalDeployment(o *Orchestrator, snapshot *NetworkDeployment) *NetworkDeployment {
	if snapshot != nil {
		return snapshot
	}
	return o.networkDeploymentFromState(o.observedRuntimeNetwork())
}

func (o *Orchestrator) updateNetworkStateAfterDeleteSuccess() {
	o.invalidateVPCScopedWorkerState()
	o.StateProject.Network = state.Network{}
	if o.Project != nil && o.Project.Network != nil {
		o.Project.Network.State = types.NetworkState{}
	}
}

func (o *Orchestrator) updatePlanAfterNetworkDeleteSuccess() {
	if o.Project.Network == nil {
		return
	}
	o.Project.Network.Plan.Foundation.Enabled = false
	o.Project.Network.Plan.Foundation.OnDeploy = ""
	o.Project.Network.Plan.Edge.Enabled = false
	o.Project.Network.Plan.Edge.OnDeploy = ""
	o.recordDesiredNetwork()
}

func stripEdgeFromNetworkDeployment(deployment *NetworkDeployment) {
	if deployment == nil {
		return
	}
	if deployment.Resources != nil {
		delete(deployment.Resources, "load_balancer_arn")
		delete(deployment.Resources, "load_balancer_name")
		delete(deployment.Resources, "target_group_arn")
		delete(deployment.Resources, "base_sg_id")
		delete(deployment.Resources, "alb_sg_id")
		deleteIndexedDeploymentResourceKeys(deployment.Resources, "nat_eip_allocation_id")
		deleteIndexedDeploymentResourceKeys(deployment.Resources, "nat_gateway_id")
		deleteIndexedDeploymentResourceKeys(deployment.Resources, "private_route_table_id")
	}
	deployment.LoadBalancerURL = ""
	deployment.ListenerARN = ""
	deployment.ListenerHTTPSARN = ""
}

func deleteIndexedDeploymentResourceKeys(resources map[string]string, prefix string) {
	prefixDot := prefix + "."
	for key := range resources {
		if strings.HasPrefix(key, prefixDot) {
			delete(resources, key)
		}
	}
}

func (o *Orchestrator) updateNetworkStateAfterEdgeDelete(network *types.Network) {
	observedNetwork := o.observedRuntimeNetwork()
	if observedNetwork == nil {
		observedNetwork = &types.Network{}
	}
	if o.Project.Network != nil {
		o.Project.Network.Plan.Edge.Enabled = false
		o.Project.Network.Plan.Edge.OnDeploy = ""
		o.recordDesiredNetwork()
	}

	deployment := o.networkDeploymentFromState(observedNetwork)
	stripEdgeFromNetworkDeployment(deployment)

	now := time.Now().UTC().Format(time.RFC3339)
	attempt := 1
	startedAt := now
	if journal := networkJournal(observedNetwork); journal != nil {
		if journal.Attempt > 0 {
			attempt = journal.Attempt
		}
		if journal.StartedAt != "" {
			startedAt = journal.StartedAt
		}
	}

	journal := successJournalFromPrior(
		priorJournalFromAttemptStartedAt(attempt, startedAt),
		startedAt,
		state.OperationCreate,
		types.StepAWSDeployComplete,
		now,
		mapJournalResourcesFromDeployment(deployment, types.StepAWSDeployComplete, state.ResourceStatusPresent, ""),
		string(types.NetworkStatusFoundationReady),
		priorJournalAttemptOnly,
	)
	observedNetwork.State.Status = types.NetworkStatusFoundationReady
	if deployment.Provider == "aws" {
		prev := observedNetwork.State.AWS
		planCIDR := ""
		if o.Project != nil && o.Project.Network != nil {
			planCIDR = o.Project.Network.Plan.FoundationCIDR()
		}
		observedNetwork.State.AWS = mergeNetworkStateAWS(prev, networkStateFromDeployment(deployment), planCIDR)
	}
	observedNetwork.State.SetAWSDeployJournal(journal)
	o.commitObservedNetwork(observedNetwork)
	o.refreshNetworkView()
}

func completedNetworkCreateJournal(attempt int, startedAt, completedAt string, deployment *NetworkDeployment) *state.AWSDeployJournal {
	return successJournalSnapshot(
		priorJournalFromAttemptStartedAt(attempt, startedAt),
		startedAt,
		state.OperationCreate,
		types.StepAWSDeployComplete,
		completedAt,
		mapJournalResourcesFromDeployment(deployment, types.StepAWSDeployComplete, state.ResourceStatusPresent, ""),
		priorJournalAttemptOnly,
	)
}

func (o *Orchestrator) updateNetworkStateAfterDeleteFailure(network *types.Network, cause error, snapshot *NetworkDeployment) {
	observedNetwork := o.observedRuntimeNetwork()
	now := time.Now().UTC().Format(time.RFC3339)
	errMsg := "delete failed"
	failedAt := types.StepAWSDeleteStart

	if cause != nil {
		errMsg = cause.Error()
		var stepErr *StepError
		if errors.As(cause, &stepErr) && stepErr != nil && stepErr.StepKey != "" {
			failedAt = stepErr.StepKey
		}
	}

	if observedNetwork == nil {
		observedNetwork = &types.Network{}
	}

	attempt := 1
	startedAt := now
	if journal := networkJournal(observedNetwork); journal != nil {
		if journal.Operation == state.OperationDelete && journal.Status == state.StatusRunning {
			if journal.Attempt > 0 {
				attempt = journal.Attempt
			}
			if journal.StartedAt != "" {
				startedAt = journal.StartedAt
			}
		} else if journal.Attempt > 0 {
			attempt = journal.Attempt + 1
		}
	}

	setNetworkJournal(observedNetwork, &state.AWSDeployJournal{
		Version:     1,
		Operation:   state.OperationDelete,
		Attempt:     attempt,
		Status:      state.StatusFailed,
		CurrentStep: failedAt,
		StartedAt:   startedAt,
		UpdatedAt:   now,
		Error:       errMsg,
		Steps: map[string]state.Step{
			failedAt: {
				Status:      state.StatusFailed,
				CompletedAt: now,
				Error:       errMsg,
			},
		},
		Resources: mapJournalResourcesFromDeployment(networkFailureJournalDeployment(o, snapshot), failedAt, state.ResourceStatusError, errMsg),
	})
	o.commitObservedNetwork(observedNetwork)
	o.refreshNetworkView()
}

// networkDeploymentFromState builds a NetworkDeployment from the persisted
// network state journal resources. Used for delete and resume scenarios.
func (o *Orchestrator) networkDeploymentFromState(network *types.Network) *NetworkDeployment {
	region := ""
	if o.Project != nil && o.Project.Provider.AWS != nil {
		region = o.Project.Provider.AWS.Region
	}
	deployment := &NetworkDeployment{
		Provider:       "aws",
		Region:         region,
		Resources:      map[string]string{},
		ModelArtifacts: map[string]NetworkModelArtifact{},
	}
	// Project-scoped storage bucket.
	if aws := o.StateProject.Provider.AWS; aws != nil {
		deployment.Resources["staging_bucket_name"] = aws.Storage.BucketName
		deployment.AccountID = aws.AccountID
		if deployment.Region == "" {
			deployment.Region = aws.Region
		}
	}
	if network == nil {
		return deployment
	}

	journal := networkJournal(network)
	if journal == nil {
		enrichNetworkDeploymentFromAWSState(deployment, network)
		return deployment
	}
	res := journal.Resources
	if res != nil {
		deployment.Resources["vpc_id"] = res[types.ResourceKeyVPC].ID
		deployment.Resources["internet_gateway_id"] = res[types.ResourceKeyIGW].ID
		deployment.Resources["load_balancer_arn"] = res[types.ResourceKeyALB].ARN
		deployment.Resources["target_group_arn"] = res[types.ResourceKeyTargetGroup].ARN
		deployment.Resources["alb_sg_id"] = res[types.ResourceKeySecGroupALB].ID
		deployment.Resources["base_sg_id"] = res[types.ResourceKeySecGroupBase].ID
		for i := 0; ; i++ {
			key := types.ResourceKeyNATEIPAt(i)
			r, ok := res[key]
			if !ok {
				break
			}
			if r.ID != "" {
				deployment.Resources[fmt.Sprintf("nat_eip_allocation_id.%d", i)] = r.ID
			}
		}
		for i := 0; ; i++ {
			key := types.ResourceKeyNATGatewayAt(i)
			r, ok := res[key]
			if !ok {
				break
			}
			if r.ID != "" {
				deployment.Resources[fmt.Sprintf("nat_gateway_id.%d", i)] = r.ID
			}
		}
		for i := 0; ; i++ {
			key := types.ResourceKeyRouteTablePrivateAt(i)
			r, ok := res[key]
			if !ok {
				break
			}
			if r.ID != "" {
				deployment.Resources[fmt.Sprintf("private_route_table_id.%d", i)] = r.ID
			}
		}
		if deployment.Resources["staging_bucket_name"] == "" {
			deployment.Resources["staging_bucket_name"] = res[types.ResourceKeyStagingBucket].Name
		}
		deployment.ListenerARN = res[types.ResourceKeyListenerHTTP].ARN
		deployment.ListenerHTTPSARN = res[types.ResourceKeyListenerHTTPS].ARN
		deployment.LoadBalancerURL = res[types.ResourceKeyALB].DNS
		deployment.PublicRouteTableID = res[types.ResourceKeyRouteTable].ID

		for i := 0; ; i++ {
			key := fmt.Sprintf("%s.%d", types.ResourceKeySubnetPublic, i)
			r, ok := res[key]
			if !ok {
				break
			}
			if r.ID != "" {
				deployment.PublicSubnetIDs = append(deployment.PublicSubnetIDs, r.ID)
			}
		}
		for i := 0; ; i++ {
			key := fmt.Sprintf("%s.%d", types.ResourceKeySubnetPrivate, i)
			r, ok := res[key]
			if !ok {
				break
			}
			if r.ID != "" {
				deployment.PrivateSubnetIDs = append(deployment.PrivateSubnetIDs, r.ID)
			}
		}
	}

	enrichNetworkDeploymentFromAWSState(deployment, network)
	if deployment.VPCCIDR == "" && o.Project != nil && o.Project.Network != nil {
		deployment.VPCCIDR = o.Project.Network.Plan.FoundationCIDR()
	}
	return deployment
}

func (o *Orchestrator) markNetworkJournalRunning(network *types.Network, operation state.Operation, stepKey string) {
	o.journal.MarkRunning(network, operation, stepKey)
	o.refreshNetworkView()
}

// networkStateFromDeployment builds the runtime NetworkStateAWS from a NetworkDeployment.
func networkStateFromDeployment(deployment *NetworkDeployment) *types.NetworkStateAWS {
	if deployment == nil {
		return nil
	}

	subnets := make([]types.NetworkStateAWSSubnet, 0, len(deployment.PublicSubnetIDs)+len(deployment.PrivateSubnetIDs))
	for i, id := range deployment.PublicSubnetIDs {
		sub := types.NetworkStateAWSSubnet{ID: id, Public: true, Status: nodeStatusFromID(id)}
		if i < len(deployment.AvailabilityZones) {
			sub.AvailabilityZone = deployment.AvailabilityZones[i]
		}
		if i < len(deployment.PublicSubnetCIDRs) {
			sub.CIDR = deployment.PublicSubnetCIDRs[i]
		}
		subnets = append(subnets, sub)
	}
	for i, id := range deployment.PrivateSubnetIDs {
		sub := types.NetworkStateAWSSubnet{ID: id, Public: false, Status: nodeStatusFromID(id)}
		azIndex := len(deployment.PublicSubnetIDs) + i
		if azIndex < len(deployment.AvailabilityZones) {
			sub.AvailabilityZone = deployment.AvailabilityZones[azIndex]
		}
		if i < len(deployment.PrivateSubnetCIDRs) {
			sub.CIDR = deployment.PrivateSubnetCIDRs[i]
		}
		subnets = append(subnets, sub)
	}

	res := deployment.Resources
	foundation := types.NetworkStateAWSFoundation{
		VPC: types.NetworkStateAWSVPC{
			ID:     res["vpc_id"],
			CIDR:   deployment.VPCCIDR,
			Status: nodeStatusFromID(res["vpc_id"]),
		},
		IGW: types.NetworkStateAWSIGW{
			ID:     res["internet_gateway_id"],
			Status: nodeStatusFromID(res["internet_gateway_id"]),
		},
		AvailabilityZones: append([]string(nil), deployment.AvailabilityZones...),
		AZCount:           len(deployment.AvailabilityZones),
		Subnets:           subnets,
		Readiness: types.NetworkStateAWSFoundationReadiness{
			PublicRouting: state.PublicRoutingReady,
		},
	}
	if deployment.PublicRouteTableID != "" {
		foundation.RouteTables = []types.NetworkStateAWSRouteTable{{
			ID:     deployment.PublicRouteTableID,
			Public: true,
			Status: state.ResourceNodeStatusReady,
		}}
	}
	for i := 0; ; i++ {
		key := fmt.Sprintf("private_route_table_id.%d", i)
		id, ok := deployment.Resources[key]
		if !ok {
			break
		}
		if id != "" {
			foundation.RouteTables = append(foundation.RouteTables, types.NetworkStateAWSRouteTable{
				ID:     id,
				Public: false,
			})
		}
	}

	aws := &types.NetworkStateAWS{Foundation: foundation}

	if lbARN := res["load_balancer_arn"]; lbARN != "" || deployment.LoadBalancerURL != "" ||
		res["alb_sg_id"] != "" || res["base_sg_id"] != "" || deployment.ListenerARN != "" ||
		deployment.ListenerHTTPSARN != "" || deployment.WebACLARN != "" {
		edge := &types.NetworkStateAWSEdge{
			SecurityGroups: types.NetworkStateAWSSecurityGroups{
				LoadBalancerSGID: res["alb_sg_id"],
				BaseSGID:         res["base_sg_id"],
			},
		}
		if lbARN != "" || deployment.LoadBalancerURL != "" {
			edge.LoadBalancer = &types.NetworkStateAWSLoadBalancer{
				ARN:     lbARN,
				Name:    res["load_balancer_name"],
				DNSName: deployment.LoadBalancerURL,
			}
		}
		if deployment.ListenerARN != "" {
			edge.Listeners = append(edge.Listeners, types.NetworkStateAWSListener{
				ARN:      deployment.ListenerARN,
				Port:     80,
				Protocol: "HTTP",
			})
		}
		if deployment.ListenerHTTPSARN != "" {
			edge.Listeners = append(edge.Listeners, types.NetworkStateAWSListener{
				ARN:      deployment.ListenerHTTPSARN,
				Port:     443,
				Protocol: "HTTPS",
			})
		}
		if deployment.WebACLARN != "" {
			edge.WAF = &types.NetworkStateAWSWAF{
				ARN:                 deployment.WebACLARN,
				Associated:          deployment.EdgeWAFAssociated,
				RateLimitPerFiveMin: deployment.EdgeWAFRateLimitPerFiveMin,
				ChatBodySizePolicy:  deployment.EdgeWAFChatBodySizePolicy,
			}
		}
		if natID := deployment.Resources["nat_gateway_id.0"]; natID != "" {
			edge.NatGatewayID = natID
		}
		if eipID := deployment.Resources["nat_eip_allocation_id.0"]; eipID != "" {
			edge.NatEIPAllocationID = eipID
		}
		aws.Edge = edge
	}
	return aws
}

func nodeStatusFromID(id string) state.ResourceNodeStatus {
	if id != "" {
		return state.ResourceNodeStatusReady
	}
	return state.ResourceNodeStatusPending
}

func enrichNetworkDeploymentFromAWSState(deployment *NetworkDeployment, network *types.Network) {
	if deployment == nil || network == nil || network.State.AWS == nil {
		return
	}
	aws := network.State.AWS
	foundation := aws.Foundation
	if deployment.Resources["vpc_id"] == "" {
		deployment.Resources["vpc_id"] = foundation.VPC.ID
	}
	if deployment.Resources["internet_gateway_id"] == "" {
		deployment.Resources["internet_gateway_id"] = foundation.IGW.ID
	}
	if deployment.PublicRouteTableID == "" {
		for _, rt := range foundation.RouteTables {
			if rt.Public && rt.ID != "" {
				deployment.PublicRouteTableID = rt.ID
				break
			}
		}
	}
	if len(deployment.PublicSubnetIDs) == 0 || len(deployment.PrivateSubnetIDs) == 0 {
		for _, sub := range foundation.Subnets {
			if sub.ID == "" {
				continue
			}
			if sub.Public {
				deployment.PublicSubnetIDs = appendUniqueString(deployment.PublicSubnetIDs, sub.ID)
				continue
			}
			deployment.PrivateSubnetIDs = appendUniqueString(deployment.PrivateSubnetIDs, sub.ID)
		}
	}
	if deployment.VPCCIDR == "" {
		deployment.VPCCIDR = foundation.VPC.CIDR
	}
	if aws.Edge != nil && aws.Edge.WAF != nil {
		if deployment.Resources["web_acl_arn"] == "" {
			deployment.Resources["web_acl_arn"] = aws.Edge.WAF.ARN
		}
		if deployment.WebACLARN == "" {
			deployment.WebACLARN = aws.Edge.WAF.ARN
		}
		deployment.EdgeWAFAssociated = aws.Edge.WAF.Associated
		deployment.EdgeWAFRateLimitPerFiveMin = aws.Edge.WAF.RateLimitPerFiveMin
		deployment.EdgeWAFChatBodySizePolicy = aws.Edge.WAF.ChatBodySizePolicy
	}
	if len(deployment.AvailabilityZones) == 0 && len(foundation.AvailabilityZones) > 0 {
		deployment.AvailabilityZones = append([]string(nil), foundation.AvailabilityZones...)
	}
	if len(deployment.PublicSubnetCIDRs) == 0 || len(deployment.PrivateSubnetCIDRs) == 0 {
		publicCIDRs := make([]string, len(deployment.PublicSubnetIDs))
		privateCIDRs := make([]string, len(deployment.PrivateSubnetIDs))
		for _, sub := range foundation.Subnets {
			if sub.ID == "" {
				continue
			}
			for i, id := range deployment.PublicSubnetIDs {
				if id == sub.ID && sub.CIDR != "" {
					publicCIDRs[i] = sub.CIDR
				}
			}
			for i, id := range deployment.PrivateSubnetIDs {
				if id == sub.ID && sub.CIDR != "" {
					privateCIDRs[i] = sub.CIDR
				}
			}
		}
		if len(deployment.PublicSubnetCIDRs) == 0 {
			deployment.PublicSubnetCIDRs = publicCIDRs
		}
		if len(deployment.PrivateSubnetCIDRs) == 0 {
			deployment.PrivateSubnetCIDRs = privateCIDRs
		}
	}
	if len(deployment.AvailabilityZones) == 0 {
		azs := make([]string, len(deployment.PublicSubnetIDs)+len(deployment.PrivateSubnetIDs))
		for _, sub := range foundation.Subnets {
			for i, id := range deployment.PublicSubnetIDs {
				if id == sub.ID && sub.AvailabilityZone != "" {
					azs[i] = sub.AvailabilityZone
				}
			}
			for i, id := range deployment.PrivateSubnetIDs {
				if id == sub.ID && sub.AvailabilityZone != "" {
					azs[len(deployment.PublicSubnetIDs)+i] = sub.AvailabilityZone
				}
			}
		}
		if len(azs) > 0 {
			deployment.AvailabilityZones = azs
		}
	}
	if aws.Edge != nil {
		if deployment.Resources["alb_sg_id"] == "" {
			deployment.Resources["alb_sg_id"] = aws.Edge.SecurityGroups.LoadBalancerSGID
		}
		if deployment.Resources["base_sg_id"] == "" {
			deployment.Resources["base_sg_id"] = aws.Edge.SecurityGroups.BaseSGID
		}
		if deployment.Resources["load_balancer_arn"] == "" && aws.Edge.LoadBalancer != nil {
			deployment.Resources["load_balancer_arn"] = aws.Edge.LoadBalancer.ARN
		}
		if deployment.Resources["load_balancer_name"] == "" && aws.Edge.LoadBalancer != nil {
			deployment.Resources["load_balancer_name"] = aws.Edge.LoadBalancer.Name
		}
		if deployment.LoadBalancerURL == "" && aws.Edge.LoadBalancer != nil {
			deployment.LoadBalancerURL = aws.Edge.LoadBalancer.DNSName
		}
		for _, l := range aws.Edge.Listeners {
			if l.ARN == "" {
				continue
			}
			proto := strings.ToUpper(l.Protocol)
			switch {
			case proto == "HTTPS" || l.Port == 443:
				if deployment.ListenerHTTPSARN == "" {
					deployment.ListenerHTTPSARN = l.ARN
				}
			default:
				if deployment.ListenerARN == "" {
					deployment.ListenerARN = l.ARN
				}
			}
		}
	}
}

func appendUniqueString(values []string, value string) []string {
	if value == "" {
		return values
	}
	for _, existing := range values {
		if existing == value {
			return values
		}
	}
	return append(values, value)
}

func mergeNetworkStateAWS(prev, next *types.NetworkStateAWS, planCIDR string) *types.NetworkStateAWS {
	if next == nil {
		return prev
	}
	if prev == nil {
		return next
	}

	mergedFoundation := next.Foundation
	if mergedFoundation.VPC.CIDR == "" {
		mergedFoundation.VPC.CIDR = prev.Foundation.VPC.CIDR
	}
	if mergedFoundation.VPC.CIDR == "" {
		mergedFoundation.VPC.CIDR = planCIDR
	}
	if len(mergedFoundation.AvailabilityZones) == 0 {
		mergedFoundation.AvailabilityZones = append([]string(nil), prev.Foundation.AvailabilityZones...)
	}
	if mergedFoundation.AZCount == 0 {
		mergedFoundation.AZCount = prev.Foundation.AZCount
	}
	if mergedFoundation.IGW.ID == "" {
		mergedFoundation.IGW = prev.Foundation.IGW
	}
	if len(mergedFoundation.RouteTables) == 0 {
		mergedFoundation.RouteTables = append([]types.NetworkStateAWSRouteTable(nil), prev.Foundation.RouteTables...)
	}
	mergedFoundation.Subnets = mergeNetworkSubnets(prev.Foundation.Subnets, next.Foundation.Subnets)
	if mergedFoundation.AZCount == 0 && len(mergedFoundation.AvailabilityZones) > 0 {
		mergedFoundation.AZCount = len(mergedFoundation.AvailabilityZones)
	}

	mergedEdge := mergeNetworkEdge(prev.Edge, next.Edge)
	return &types.NetworkStateAWS{
		Foundation: mergedFoundation,
		Edge:       mergedEdge,
	}
}

func mergeNetworkEdge(prev, next *types.NetworkStateAWSEdge) *types.NetworkStateAWSEdge {
	// nil next means edge was intentionally cleared (e.g. edge delete).
	if next == nil {
		return nil
	}
	if prev == nil {
		return next
	}
	merged := *next
	if len(merged.Certificates) == 0 && len(prev.Certificates) > 0 {
		merged.Certificates = append([]types.NetworkStateAWSCertificate(nil), prev.Certificates...)
	}
	merged.Listeners = mergeNetworkListeners(prev.Listeners, next.Listeners)
	if merged.LoadBalancer == nil {
		merged.LoadBalancer = prev.LoadBalancer
	}
	if merged.NatGatewayID == "" {
		merged.NatGatewayID = prev.NatGatewayID
	}
	if merged.NatEIPAllocationID == "" {
		merged.NatEIPAllocationID = prev.NatEIPAllocationID
	}
	return &merged
}

func mergeNetworkListeners(prev, next []types.NetworkStateAWSListener) []types.NetworkStateAWSListener {
	if len(next) == 0 {
		return append([]types.NetworkStateAWSListener(nil), prev...)
	}
	byARN := make(map[string]types.NetworkStateAWSListener, len(prev)+len(next))
	order := make([]string, 0, len(prev)+len(next))
	for _, l := range prev {
		if l.ARN == "" {
			continue
		}
		if _, ok := byARN[l.ARN]; !ok {
			order = append(order, l.ARN)
		}
		byARN[l.ARN] = l
	}
	for _, l := range next {
		if l.ARN == "" {
			continue
		}
		if _, ok := byARN[l.ARN]; !ok {
			order = append(order, l.ARN)
		}
		prevL := byARN[l.ARN]
		if l.Port == 0 {
			l.Port = prevL.Port
		}
		if l.Protocol == "" {
			l.Protocol = prevL.Protocol
		}
		byARN[l.ARN] = l
	}
	out := make([]types.NetworkStateAWSListener, 0, len(order))
	for _, arn := range order {
		out = append(out, byARN[arn])
	}
	return out
}

func mergeNetworkSubnets(prev, next []types.NetworkStateAWSSubnet) []types.NetworkStateAWSSubnet {
	if len(next) == 0 {
		return append([]types.NetworkStateAWSSubnet(nil), prev...)
	}
	prevByID := make(map[string]types.NetworkStateAWSSubnet, len(prev))
	for _, sub := range prev {
		if sub.ID != "" {
			prevByID[sub.ID] = sub
		}
	}
	merged := make([]types.NetworkStateAWSSubnet, len(next))
	for i, sub := range next {
		merged[i] = sub
		if prevSub, ok := prevByID[sub.ID]; ok {
			if merged[i].CIDR == "" {
				merged[i].CIDR = prevSub.CIDR
			}
			if merged[i].AvailabilityZone == "" {
				merged[i].AvailabilityZone = prevSub.AvailabilityZone
			}
		}
	}
	return merged
}

func (o *Orchestrator) updateNetworkJournalFromStepEvent(_ string, operation state.Operation, event deployment.StepEvent) error {
	if err := o.journal.RecordStepEvent("", operation, event); err != nil {
		return err
	}
	o.refreshNetworkView()
	return nil
}

func mapJournalResourcesFromDeployment(dep *NetworkDeployment, lastStep string, status state.ResourceStatus, errMsg string) map[string]state.AWSDeployResource {
	return deployment.MapNetworkJournalResourcesFromDeployment(dep, lastStep, status, errMsg)
}

func mapServiceJournalResourcesFromDeployment(dep *ServiceDeployment, lastStep string, status state.ResourceStatus, errMsg string) map[string]state.AWSDeployResource {
	return deployment.MapServiceJournalResourcesFromDeployment(dep, lastStep, status, errMsg)
}

func networkJournal(network *types.Network) *state.AWSDeployJournal {
	if network == nil || network.State.AWS == nil {
		return nil
	}
	return network.State.AWS.DeployJournal
}

func setNetworkJournal(network *types.Network, journal *state.AWSDeployJournal) {
	if network == nil {
		return
	}
	if network.State.AWS == nil {
		network.State.AWS = &types.NetworkStateAWS{}
	}
	network.State.AWS.DeployJournal = journal
}

func (o *Orchestrator) commitObservedNetwork(network *types.Network) {
	if network == nil {
		o.StateProject.Network = state.Network{}
		return
	}
	o.StateProject.Network = cloneInputNetwork(repository.ObservedNetworkState(network.State))
}
