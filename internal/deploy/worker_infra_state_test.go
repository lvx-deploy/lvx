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
	"testing"

	"lvx-deploy/internal/repository"
	"lvx-deploy/internal/types"
	"lvx-deploy/internal/types/common"
	"lvx-deploy/internal/types/state"
)

func TestInvalidateVPCScopedWorkerState_ClearsSecurityGroupsAndQueues(t *testing.T) {
	proj := &state.Project{
		Provider: state.ProjectProvider{
			AWS: &state.ProviderAWS{
				ModelWorkerInfra: state.WorkerInfra{
					IAMRoleName:         "lvx-model-worker",
					InstanceProfileName: "lvx-model-worker",
					SGID:                "sg-model",
				},
				ImageBuildWorkerInfra: state.WorkerInfra{
					SGID: "sg-img",
				},
				TempEC2Workers: state.StagingWorkers{
					ModelStaging: common.StagingQueue{
						Worker: &common.StagingWorkerSnapshot{InstanceID: "i-model"},
					},
				},
			},
		},
	}

	o := &Orchestrator{StateProject: proj}
	o.invalidateVPCScopedWorkerState()
	aws := proj.Provider.AWS

	if aws.ModelWorkerInfra.SGID != "" {
		t.Fatalf("model sg = %q, want empty", aws.ModelWorkerInfra.SGID)
	}
	if aws.ModelWorkerInfra.IAMRoleName != "lvx-model-worker" {
		t.Fatalf("model iam = %q, want preserved", aws.ModelWorkerInfra.IAMRoleName)
	}
	if aws.ImageBuildWorkerInfra.SGID != "" {
		t.Fatalf("image sg = %q, want empty", aws.ImageBuildWorkerInfra.SGID)
	}
	if aws.TempEC2Workers.ModelStaging.Worker != nil {
		t.Fatalf("temp workers = %+v, want cleared", aws.TempEC2Workers)
	}
}

func TestUpdateNetworkStateAfterDeleteSuccess_ClearsWorkerInfra(t *testing.T) {
	o := &Orchestrator{
		StateProject: testObserved(&types.Project{
			Network: &types.Network{
				State: types.NetworkState{
					AWS: &types.NetworkStateAWS{
						Foundation: types.NetworkStateAWSFoundation{
							VPC: types.NetworkStateAWSVPC{ID: "vpc-old"},
						},
					},
				},
			},
			StateProvider: state.ProjectProvider{
				AWS: &state.ProviderAWS{
					ImageBuildWorkerInfra: state.WorkerInfra{SGID: "sg-img"},
				},
			},
		}),
	}
	attachTestWorkspace(o, nil)

	o.updateNetworkStateAfterDeleteSuccess()

	if o.StateProject.Network.Deployed() || o.StateProject.Network.AWS != nil {
		t.Fatal("expected network state cleared")
	}
	if o.StateProject.Provider.AWS.ImageBuildWorkerInfra.SGID != "" {
		t.Fatalf("image sg = %q, want empty", o.StateProject.Provider.AWS.ImageBuildWorkerInfra.SGID)
	}
}

func TestUpdateNetworkStateAfterFoundationDeploy_PreservesReadyWhenEdgePresent(t *testing.T) {
	t.Chdir(t.TempDir())
	o := &Orchestrator{
		Project: &types.Project{
			ID: "prj-test1234",
			Network: &types.Network{
				Plan: types.NetworkConfig{
					Edge: types.NetworkEdgeConfig{Enabled: true},
				},
			},
		},
		StateProject: testObserved(&types.Project{
			ID: "prj-test1234",
			Network: &types.Network{
				State: types.NetworkState{
					Status: types.NetworkStatusReady,
					AWS: &types.NetworkStateAWS{
						Foundation: types.NetworkStateAWSFoundation{
							VPC: types.NetworkStateAWSVPC{ID: "vpc-1", CIDR: "10.0.0.0/16"},
						},
						Edge: &types.NetworkStateAWSEdge{
							SecurityGroups: types.NetworkStateAWSSecurityGroups{LoadBalancerSGID: "sg-alb", BaseSGID: "sg-base"},
							LoadBalancer: &types.NetworkStateAWSLoadBalancer{
								ARN:     "arn:alb",
								DNSName: "alb.example",
							},
							Listeners: []types.NetworkStateAWSListener{{ARN: "arn:https", Port: 443, Protocol: "HTTPS"}},
							WAF:       &types.NetworkStateAWSWAF{ARN: "arn:waf", Associated: true, RateLimitPerFiveMin: 1000},
						},
						DeployJournal: &state.AWSDeployJournal{
							Status: state.StatusSuccess,
							Resources: map[string]state.AWSDeployResource{
								types.ResourceKeyALB:             {ARN: "arn:alb", Status: state.ResourceStatusPresent},
								types.ResourceKeyNATGatewayAt(0): {ID: "nat-1", Status: state.ResourceStatusPresent},
							},
						},
					},
				},
			},
		}),
	}
	attachTestWorkspace(o, repository.New())

	deployment := &NetworkDeployment{
		Provider:           "aws",
		Resources:          map[string]string{"vpc_id": "vpc-1", "internet_gateway_id": "igw-1"},
		VPCCIDR:            "10.0.0.0/16",
		AvailabilityZones:  []string{"us-west-2a"},
		PublicSubnetIDs:    []string{"subnet-pub"},
		PublicSubnetCIDRs:  []string{"10.0.0.0/20"},
		PublicRouteTableID: "rtb-public",
		CreatedAt:          "2026-01-01T00:00:00Z",
		UpdatedAt:          "2026-01-01T00:01:00Z",
	}

	o.updateNetworkStateAfterFoundationDeploy(o.observedRuntimeNetwork(), deployment)

	if o.StateProject.Network.Status != types.NetworkStatusReady {
		t.Fatalf("status=%q want READY after foundation repair with edge present", o.StateProject.Network.Status)
	}
	if o.StateProject.Network.AWS == nil || o.StateProject.Network.AWS.Edge.LoadBalancer == nil ||
		o.StateProject.Network.AWS.Edge.LoadBalancer.ARN != "arn:alb" {
		t.Fatal("expected edge ALB to be preserved in structured state")
	}
	j := o.StateProject.Network.AWS.DeployJournal
	if j == nil || j.Status != state.StatusSuccess {
		t.Fatalf("journal=%+v want success", j)
	}
	if _, ok := j.Resources[types.ResourceKeyALB]; !ok {
		t.Fatal("expected ALB journal resource preserved")
	}
	projection := o.networkDeploymentForService(types.Service{})
	if projection.Resources["vpc_id"] != "vpc-1" || projection.Resources["load_balancer_arn"] != "arn:alb" || len(projection.PublicSubnetIDs) != 1 || projection.PublicSubnetIDs[0] != "subnet-pub" {
		t.Fatalf("provider projection lost repaired foundation or existing edge: %+v", projection)
	}
	if projection.Resources["alb_sg_id"] != "sg-alb" || projection.Resources["nat_gateway_id.0"] != "nat-1" || projection.ListenerHTTPSARN != "arn:https" || projection.WebACLARN != "arn:waf" || !projection.EdgeWAFAssociated {
		t.Fatalf("provider projection lost edge security or egress: %+v", projection)
	}
	if err := o.WriteObservedState(); err != nil {
		t.Fatal(err)
	}
	reloaded, err := o.projectRepository().ReadState()
	if err != nil {
		t.Fatal(err)
	}
	if reloaded.Network.AWS == nil || reloaded.Network.AWS.Edge.WAF == nil || reloaded.Network.AWS.Edge.WAF.ARN != "arn:waf" || reloaded.Network.AWS.DeployJournal.Resources[types.ResourceKeyNATGatewayAt(0)].ID != "nat-1" {
		t.Fatalf("reloaded state lost WAF or NAT resources: %+v", reloaded.Network)
	}
}

func TestUpdateNetworkStateAfterFoundationDeploy_InvalidatesWorkerInfraOnVPCChange(t *testing.T) {
	o := &Orchestrator{
		Project: &types.Project{
			Network: &types.Network{},
		},
		StateProject: testObserved(&types.Project{
			Network: &types.Network{
				State: types.NetworkState{
					AWS: &types.NetworkStateAWS{
						Foundation: types.NetworkStateAWSFoundation{
							VPC: types.NetworkStateAWSVPC{ID: "vpc-old", CIDR: "10.0.0.0/16"},
						},
					},
				},
			},
			StateProvider: state.ProjectProvider{
				AWS: &state.ProviderAWS{
					ImageBuildWorkerInfra: state.WorkerInfra{SGID: "sg-stale"},
				},
			},
		}),
	}
	attachTestWorkspace(o, nil)

	deployment := &NetworkDeployment{
		Provider:           "aws",
		Resources:          map[string]string{"vpc_id": "vpc-new", "internet_gateway_id": "igw-new"},
		VPCCIDR:            "10.0.0.0/16",
		AvailabilityZones:  []string{"us-west-2a"},
		PublicSubnetIDs:    []string{"subnet-pub"},
		PublicSubnetCIDRs:  []string{"10.0.0.0/20"},
		PublicRouteTableID: "rtb-public",
		CreatedAt:          "2026-01-01T00:00:00Z",
		UpdatedAt:          "2026-01-01T00:01:00Z",
	}

	o.updateNetworkStateAfterFoundationDeploy(o.observedRuntimeNetwork(), deployment)

	if o.StateProject.Network.AWS.Foundation.VPC.ID != "vpc-new" {
		t.Fatalf("vpc = %q, want vpc-new", o.StateProject.Network.AWS.Foundation.VPC.ID)
	}
	if o.StateProject.Provider.AWS.ImageBuildWorkerInfra.SGID != "" {
		t.Fatalf("image sg = %q, want empty after vpc change", o.StateProject.Provider.AWS.ImageBuildWorkerInfra.SGID)
	}
}
