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
	"fmt"
	"testing"

	"lvx-deploy/internal/repository"
	"lvx-deploy/internal/types"
	"lvx-deploy/internal/types/common"
	"lvx-deploy/internal/types/state"
)

func TestNetworkStateFromDeployment_IncludesFoundationAndEdgeFields(t *testing.T) {
	deployment := &NetworkDeployment{
		Provider: "aws",
		Resources: map[string]string{
			"vpc_id":              "vpc-123",
			"internet_gateway_id": "igw-123",
			"load_balancer_arn":   "arn:alb",
			"alb_sg_id":           "sg-alb",
			"base_sg_id":          "sg-base",
		},
		VPCCIDR:                    "10.0.0.0/16",
		AvailabilityZones:          []string{"us-west-1a", "us-west-1b"},
		PublicSubnetIDs:            []string{"subnet-pub-0", "subnet-pub-1"},
		PublicSubnetCIDRs:          []string{"10.0.0.0/20", "10.0.16.0/20"},
		PrivateSubnetIDs:           []string{"subnet-priv-0", "subnet-priv-1"},
		PrivateSubnetCIDRs:         []string{"10.0.128.0/20", "10.0.144.0/20"},
		PublicRouteTableID:         "rtb-public",
		LoadBalancerURL:            "alb.example.com",
		ListenerARN:                "arn:listener",
		WebACLARN:                  "arn:waf",
		EdgeWAFAssociated:          true,
		EdgeWAFRateLimitPerFiveMin: 2000,
	}

	aws := networkStateFromDeployment(deployment)
	if aws == nil {
		t.Fatal("expected aws state")
	}
	if aws.Foundation.VPC.CIDR != "10.0.0.0/16" {
		t.Fatalf("vpc cidr = %q", aws.Foundation.VPC.CIDR)
	}
	if aws.Foundation.IGW.ID != "igw-123" {
		t.Fatalf("igw = %q", aws.Foundation.IGW.ID)
	}
	if aws.Edge == nil || aws.Edge.LoadBalancer == nil || aws.Edge.LoadBalancer.DNSName != "alb.example.com" {
		t.Fatalf("edge = %+v", aws.Edge)
	}
	if aws.Edge.WAF == nil || aws.Edge.WAF.ARN != "arn:waf" ||
		!aws.Edge.WAF.Associated || aws.Edge.WAF.RateLimitPerFiveMin != 2000 {
		t.Fatalf("waf = %+v", aws.Edge.WAF)
	}
	if len(aws.Foundation.Subnets) != 4 || aws.Foundation.Subnets[0].CIDR == "" {
		t.Fatalf("subnets = %+v", aws.Foundation.Subnets)
	}
}

func TestMergeNetworkStateAWS_PreservesFoundationMetadataAfterEdgeOnlyUpdate(t *testing.T) {
	prev := &types.NetworkStateAWS{
		Foundation: types.NetworkStateAWSFoundation{
			VPC:               types.NetworkStateAWSVPC{ID: "vpc-123", CIDR: "10.0.0.0/16"},
			AvailabilityZones: []string{"us-west-1a"},
			AZCount:           1,
			Subnets: []types.NetworkStateAWSSubnet{{
				ID: "subnet-1", CIDR: "10.0.0.0/20", AvailabilityZone: "us-west-1a", Public: true,
			}},
			IGW: types.NetworkStateAWSIGW{ID: "igw-123"},
		},
		Edge: &types.NetworkStateAWSEdge{
			LoadBalancer: &types.NetworkStateAWSLoadBalancer{ARN: "arn:old"},
		},
	}
	next := &types.NetworkStateAWS{
		Foundation: types.NetworkStateAWSFoundation{
			VPC:     types.NetworkStateAWSVPC{ID: "vpc-123"},
			Subnets: []types.NetworkStateAWSSubnet{{ID: "subnet-1", Public: true}},
		},
		Edge: &types.NetworkStateAWSEdge{
			LoadBalancer: &types.NetworkStateAWSLoadBalancer{
				ARN:     "arn:alb",
				DNSName: "alb.example.com",
			},
		},
	}

	merged := mergeNetworkStateAWS(prev, next, "")
	if merged.Foundation.VPC.CIDR != "10.0.0.0/16" {
		t.Fatalf("vpc cidr = %q", merged.Foundation.VPC.CIDR)
	}
	if merged.Foundation.Subnets[0].CIDR != "10.0.0.0/20" {
		t.Fatalf("subnet cidr = %q", merged.Foundation.Subnets[0].CIDR)
	}
	if merged.Edge == nil || merged.Edge.LoadBalancer.ARN != "arn:alb" {
		t.Fatalf("edge = %+v", merged.Edge)
	}
}

func TestMergeNetworkStateAWS_ClearsEdgeAfterDelete(t *testing.T) {
	prev := &types.NetworkStateAWS{
		Foundation: types.NetworkStateAWSFoundation{
			VPC: types.NetworkStateAWSVPC{ID: "vpc-123", CIDR: "10.0.0.0/16"},
		},
		Edge: &types.NetworkStateAWSEdge{
			LoadBalancer: &types.NetworkStateAWSLoadBalancer{
				ARN:     "arn:alb",
				DNSName: "alb.example.com",
			},
			Listeners: []types.NetworkStateAWSListener{{ARN: "arn:listener"}},
			SecurityGroups: types.NetworkStateAWSSecurityGroups{
				LoadBalancerSGID: "sg-alb",
				BaseSGID:         "sg-base",
			},
		},
	}
	next := &types.NetworkStateAWS{
		Foundation: types.NetworkStateAWSFoundation{
			VPC: types.NetworkStateAWSVPC{ID: "vpc-123", CIDR: "10.0.0.0/16"},
		},
	}

	merged := mergeNetworkStateAWS(prev, next, "")
	if merged.Edge != nil {
		t.Fatalf("expected edge cleared, got %+v", merged.Edge)
	}
}

func TestUpdatePlanAfterNetworkDeleteSuccess_PreservesFoundationConfig(t *testing.T) {
	o := &Orchestrator{
		Project: &types.Project{
			Network: &types.Network{
				Plan: types.NetworkConfig{
					Foundation: types.NetworkFoundationConfig{
						Enabled:   true,
						OnDeploy:  common.ActionDelete,
						CIDR:      "10.77.0.0/16",
						ZoneCount: 2,
					},
					Edge: types.NetworkEdgeConfig{
						Enabled:  true,
						OnDeploy: common.ActionDelete,
					},
				},
			},
		},
	}

	o.updatePlanAfterNetworkDeleteSuccess()

	if o.Project.Network == nil {
		t.Fatal("expected network plan to remain after delete")
	}
	if o.Project.Network.Plan.Foundation.Enabled {
		t.Fatal("expected foundation disabled")
	}
	if o.Project.Network.Plan.Foundation.CIDR != "10.77.0.0/16" {
		t.Fatalf("cidr = %q, want 10.77.0.0/16", o.Project.Network.Plan.Foundation.CIDR)
	}
	if o.Project.Network.Plan.Foundation.ZoneCount != 2 {
		t.Fatalf("zone_count = %d, want 2", o.Project.Network.Plan.Foundation.ZoneCount)
	}
	if o.Project.Network.Plan.Foundation.OnDeploy != "" {
		t.Fatalf("on_deploy = %q, want empty", o.Project.Network.Plan.Foundation.OnDeploy)
	}
	if o.Project.Network.Plan.Edge.Enabled {
		t.Fatal("expected edge disabled")
	}
}

func TestStripEdgeFromNetworkDeployment_RemovesNATEgressResources(t *testing.T) {
	deployment := &NetworkDeployment{
		Provider: "aws",
		Resources: map[string]string{
			"vpc_id":                   "vpc-123",
			"load_balancer_arn":        "arn:alb",
			"nat_eip_allocation_id.0":  "eipalloc-stale",
			"nat_gateway_id.0":         "nat-stale",
			"private_route_table_id.0": "rtb-private",
		},
		LoadBalancerURL: "alb.example.com",
		ListenerARN:     "arn:listener",
	}

	stripEdgeFromNetworkDeployment(deployment)

	if deployment.Resources["load_balancer_arn"] != "" {
		t.Fatal("expected load balancer ARN removed")
	}
	if deployment.Resources["nat_eip_allocation_id.0"] != "" {
		t.Fatal("expected stale NAT EIP removed from deployment resources")
	}
	if deployment.Resources["nat_gateway_id.0"] != "" {
		t.Fatal("expected stale NAT gateway removed from deployment resources")
	}
	if deployment.Resources["private_route_table_id.0"] != "" {
		t.Fatal("expected private route table removed from deployment resources")
	}
	if deployment.Resources["vpc_id"] != "vpc-123" {
		t.Fatal("expected foundation VPC id preserved")
	}

	journal := mapJournalResourcesFromDeployment(deployment, types.StepAWSDeployComplete, state.ResourceStatusPresent, "")
	if _, ok := journal[types.ResourceKeyNATEIPAt(0)]; ok {
		t.Fatal("expected NAT EIP omitted from journal after edge strip")
	}
	if _, ok := journal[types.ResourceKeyNATGatewayAt(0)]; ok {
		t.Fatal("expected NAT gateway omitted from journal after edge strip")
	}
	if _, ok := journal[types.ResourceKeyRouteTablePrivateAt(0)]; ok {
		t.Fatal("expected private route table omitted from journal after edge strip")
	}
}

func TestUpdateNetworkStateAfterEdgeDeleteDisablesEdgeInPlan(t *testing.T) {
	t.Chdir(t.TempDir())
	network := &types.Network{
		Plan: types.NetworkConfig{
			Foundation: types.NetworkFoundationConfig{
				Enabled:   true,
				CIDR:      "10.77.0.0/16",
				ZoneCount: 2,
			},
			Edge: types.NetworkEdgeConfig{
				Enabled:  true,
				OnDeploy: common.ActionDelete,
			},
		},
		State: types.NetworkState{
			Status: types.NetworkStatusReady,
			AWS: &types.NetworkStateAWS{
				Foundation: types.NetworkStateAWSFoundation{
					VPC: types.NetworkStateAWSVPC{ID: "vpc-123", CIDR: "10.77.0.0/16"},
				},
				Edge: &types.NetworkStateAWSEdge{
					LoadBalancer: &types.NetworkStateAWSLoadBalancer{ARN: "arn:alb"},
				},
			},
		},
	}
	stateNetwork := &types.Network{State: network.State}
	o := &Orchestrator{
		Project:      &types.Project{ID: "prj-test1234", Network: network},
		StateProject: testObserved(&types.Project{ID: "prj-test1234", Network: stateNetwork}),
	}
	attachTestWorkspace(o, repository.New())

	o.updateNetworkStateAfterEdgeDelete(network)

	if o.Project.Network.Plan.Edge.Enabled {
		t.Fatal("expected edge disabled in plan after successful delete")
	}
	if o.Project.Network.Plan.Edge.OnDeploy != "" {
		t.Fatalf("edge on_deploy = %q, want empty", o.Project.Network.Plan.Edge.OnDeploy)
	}
	if !o.Project.Network.Plan.Foundation.Enabled {
		t.Fatal("expected foundation to remain enabled")
	}
	if o.StateProject.Network.Status != types.NetworkStatusFoundationReady {
		t.Fatalf("network status = %q, want FOUNDATION_READY", o.StateProject.Network.Status)
	}
	journal := o.StateProject.Network.AWS.DeployJournal
	if journal == nil || journal.Status != state.StatusSuccess || journal.Resources[types.ResourceKeyVPC].ID != "vpc-123" {
		t.Fatalf("foundation journal was not retained: %+v", journal)
	}
	if o.Project.Network.State.Status != types.NetworkStatusFoundationReady || o.Project.Network.State.AWS == nil || o.Project.Network.State.AWS.Edge != nil {
		t.Fatalf("merged network state was not refreshed: %+v", o.Project.Network.State)
	}
	if err := o.WriteObservedState(); err != nil {
		t.Fatal(err)
	}
	reloaded, err := o.projectRepository().ReadState()
	if err != nil {
		t.Fatal(err)
	}
	if reloaded.Network.AWS == nil || reloaded.Network.AWS.DeployJournal == nil || reloaded.Network.AWS.DeployJournal.Resources[types.ResourceKeyVPC].ID != "vpc-123" || reloaded.Network.AWS.Edge.LoadBalancer != nil {
		t.Fatalf("reloaded state lost foundation or retained edge: %+v", reloaded.Network)
	}
}

func TestUpdateNetworkStateAfterEdgeDeleteFailure_PreservesIncrementalJournal(t *testing.T) {
	network := &types.Network{
		State: types.NetworkState{
			AWS: &types.NetworkStateAWS{
				DeployJournal: &state.AWSDeployJournal{
					Operation: state.OperationDelete,
					Status:    state.StatusRunning,
					Steps:     map[string]state.Step{},
					Resources: map[string]state.AWSDeployResource{
						types.ResourceKeyALB:         {ARN: "arn:alb", Status: state.ResourceStatusPresent},
						types.ResourceKeySecGroupALB: {ID: "sg-alb", Status: state.ResourceStatusPresent},
						types.ResourceKeyVPC:         {ID: "vpc-1", Status: state.ResourceStatusPresent},
					},
				},
			},
		},
	}
	o := &Orchestrator{
		StateProject: testObserved(&types.Project{Network: network}),
		journal:      NewJournalWriter(testObserved(&types.Project{Network: network})),
	}
	attachTestWorkspace(o, nil)

	o.updateNetworkStateAfterEdgeDeleteFailure(network, &StepError{
		StepKey: types.StepAWSDeleteSecurityGroups,
		Err:     fmt.Errorf("dependency violation"),
	})

	journal := o.StateProject.Network.AWS.DeployJournal
	if journal == nil {
		t.Fatal("expected journal")
	}
	if journal.Operation != state.OperationDelete {
		t.Fatalf("operation = %q, want delete", journal.Operation)
	}
	if journal.Status != state.StatusFailed {
		t.Fatalf("status = %q, want failed", journal.Status)
	}
	if _, ok := journal.Resources[types.ResourceKeyNATGatewayAt(0)]; ok {
		t.Fatal("NAT must not reappear in journal after edge delete failure")
	}
	if _, ok := journal.Resources[types.ResourceKeyALB]; !ok {
		t.Fatal("expected ALB still listed as remaining")
	}
}

func TestBeginNetworkEdgeDeleteJournal_SetsDeleteOperation(t *testing.T) {
	network := &types.Network{
		State: types.NetworkState{
			AWS: &types.NetworkStateAWS{
				DeployJournal: &state.AWSDeployJournal{
					Operation: state.OperationCreate,
					Status:    state.StatusSuccess,
					Resources: map[string]state.AWSDeployResource{
						types.ResourceKeyVPC: {ID: "vpc-1", Status: state.ResourceStatusPresent},
					},
				},
			},
		},
	}
	o := &Orchestrator{
		StateProject: testObserved(&types.Project{Network: network}),
		journal:      NewJournalWriter(testObserved(&types.Project{Network: network})),
	}
	attachTestWorkspace(o, nil)

	o.beginNetworkEdgeDeleteJournal(network)

	journal := o.StateProject.Network.AWS.DeployJournal
	if journal.Operation != state.OperationDelete {
		t.Fatalf("operation = %q, want delete", journal.Operation)
	}
	if journal.Resources[types.ResourceKeyVPC].ID != "vpc-1" {
		t.Fatal("expected foundation resources retained when edge delete starts")
	}
}

func TestUpdateNetworkStateAfterDeployFailure_UsesDeployerSnapshot(t *testing.T) {
	network := &types.Network{
		State: types.NetworkState{
			AWS: &types.NetworkStateAWS{
				DeployJournal: &state.AWSDeployJournal{
					Resources: map[string]state.AWSDeployResource{
						types.ResourceKeyNATEIPAt(0): {ID: "eipalloc-stale"},
					},
				},
			},
		},
	}
	o := &Orchestrator{
		StateProject: testObserved(&types.Project{Network: network}),
	}
	attachTestWorkspace(o, nil)
	snapshot := &NetworkDeployment{
		Provider: "aws",
		Resources: map[string]string{
			"vpc_id": "vpc-123",
		},
	}

	o.updateNetworkStateAfterDeployFailure(network, fmt.Errorf("deploy failed"), snapshot)

	journal := o.StateProject.Network.AWS.DeployJournal
	if journal == nil {
		t.Fatal("expected journal")
	}
	if _, ok := journal.Resources[types.ResourceKeyNATEIPAt(0)]; ok {
		t.Fatal("expected stale NAT EIP omitted from failure journal when snapshot excludes it")
	}
	if journal.Resources[types.ResourceKeyVPC].ID != "vpc-123" {
		t.Fatalf("vpc resource = %+v", journal.Resources[types.ResourceKeyVPC])
	}
}

func TestUpdateEndpointStateAfterDeployFailure_UsesDeployerSnapshot(t *testing.T) {
	endpoint := types.Endpoint{
		ID: "ept-test",
		State: state.Endpoint{
			AWS: &state.EndpointAWS{
				DeployJournal: &state.AWSDeployJournal{
					Resources: map[string]state.AWSDeployResource{
						types.ResourceKeyEndpointListenerRule: {ARN: "arn:rule-stale"},
					},
				},
			},
		},
	}
	o := &Orchestrator{
		StateProject: testObserved(&types.Project{Endpoints: []types.Endpoint{endpoint}}),
		Project:      &types.Project{Endpoints: []types.Endpoint{endpoint}},
	}
	attachTestWorkspace(o, nil)
	snapshot := &EndpointDeployment{
		Provider:   "aws",
		EndpointID: "ept-test",
		Resources: map[string]string{
			types.ResourceKeyEndpointCertificate: "arn:cert-good",
		},
		CertificateARN: "arn:cert-good",
	}

	o.updateEndpointStateAfterDeployFailure(endpoint, fmt.Errorf("deploy failed"), snapshot)

	journal := o.StateProject.Endpoints[0].AWS.DeployJournal
	if journal == nil {
		t.Fatal("expected journal")
	}
	if _, ok := journal.Resources[types.ResourceKeyEndpointListenerRule]; ok {
		t.Fatal("expected stale listener rule omitted from failure journal when snapshot excludes it")
	}
	if journal.Resources[types.ResourceKeyEndpointCertificate].ARN != "arn:cert-good" {
		t.Fatalf("certificate resource = %+v", journal.Resources[types.ResourceKeyEndpointCertificate])
	}
}

func TestUpdateServiceStateAfterDeleteFailure_UsesDeployerSnapshot(t *testing.T) {
	service := types.Service{
		ID: "srv-test",
		State: types.ServiceState{
			DeployJournal: &state.AWSDeployJournal{
				Resources: map[string]state.AWSDeployResource{
					types.ResourceKeyServiceTG: {ARN: "arn:tg-stale"},
				},
			},
		},
	}
	o := &Orchestrator{
		StateProject: testObserved(&types.Project{Services: []types.Service{service}}),
	}
	attachTestWorkspace(o, nil)
	snapshot := &ServiceDeployment{
		Provider:  "aws",
		ServiceID: "srv-test",
		Resources: map[string]string{
			types.ResourceKeyServiceSG: "sg-good",
		},
	}

	o.updateServiceStateAfterDeleteFailure(service, fmt.Errorf("delete failed"), snapshot)

	journal := o.StateProject.Services[0].AWS.DeployJournal
	if _, ok := journal.Resources[types.ResourceKeyServiceTG]; ok {
		t.Fatal("expected stale target group omitted from delete failure journal when snapshot excludes it")
	}
	if journal.Resources[types.ResourceKeyServiceSG].ID != "sg-good" {
		t.Fatalf("security group resource = %+v", journal.Resources[types.ResourceKeyServiceSG])
	}
}

func TestUpdateEndpointStateAfterDeleteFailure_UsesDeployerSnapshot(t *testing.T) {
	endpoint := types.Endpoint{
		ID: "ept-test",
		State: state.Endpoint{
			AWS: &state.EndpointAWS{
				DeployJournal: &state.AWSDeployJournal{
					Resources: map[string]state.AWSDeployResource{
						types.ResourceKeyEndpointListenerRule: {ARN: "arn:rule-stale"},
					},
				},
			},
		},
	}
	o := &Orchestrator{
		StateProject: testObserved(&types.Project{Endpoints: []types.Endpoint{endpoint}}),
		Project:      &types.Project{Endpoints: []types.Endpoint{endpoint}},
	}
	attachTestWorkspace(o, nil)
	snapshot := &EndpointDeployment{
		Provider:   "aws",
		EndpointID: "ept-test",
		Resources:  map[string]string{},
	}

	o.updateEndpointStateAfterDeleteFailure(endpoint, fmt.Errorf("delete failed"), snapshot)

	journal := o.StateProject.Endpoints[0].AWS.DeployJournal
	if _, ok := journal.Resources[types.ResourceKeyEndpointListenerRule]; ok {
		t.Fatal("expected stale listener rule omitted from delete failure journal when snapshot excludes it")
	}
}
