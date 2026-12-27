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
	"bytes"
	"context"
	"lvx-deploy/internal/deploy/render"
	"strings"
	"testing"

	"lvx-deploy/internal/clioutput"
	"lvx-deploy/internal/deploy/pipeline"
	planformat "lvx-deploy/internal/plan"
	"lvx-deploy/internal/planner"
	"lvx-deploy/internal/types"
	"lvx-deploy/internal/types/common"
	"lvx-deploy/internal/types/plan"
	"lvx-deploy/internal/types/state"
)

func TestSimulateDeployPlan_ServiceCreate(t *testing.T) {
	t.Run("existing bucket", func(t *testing.T) { testServiceCreatePreview(t, "bucket") })
	t.Run("new bucket", func(t *testing.T) { testServiceCreatePreview(t, "") })
}

func testServiceCreatePreview(t *testing.T, bucket string) {
	t.Helper()
	enabled := true
	planProj := &plan.Project{
		ID: "prj-dryrun",
		Provider: plan.Provider{
			AWS: &plan.ProviderAWS{Region: "us-west-2"},
		},
		Services: []plan.Service{{
			Component: plan.Component{
				ID:       "srv-dryrun",
				Name:     "inference",
				OnDeploy: common.ActionCreate,
			},
			ImageID:      "img-dryrun",
			InstanceType: "g5.xlarge",
			GPU:          qualifiedDryRunGPU(),
			Architecture: "x86_64",
			Accelerator:  plan.ImageAcceleratorNVIDIA,
		}},
		Images: []plan.Image{{
			Component:    plan.Component{ID: "img-dryrun", Name: "bundle"},
			ModelID:      "mdl-dryrun",
			InstanceType: "g5.xlarge",
			Resolved:     qualifiedDryRunImageResolution("sha256:dryrun"),
		}},
		Network: plan.Network{
			Foundation: plan.NetworkFoundation{
				Enabled:   &enabled,
				Cidr:      "10.77.0.0/16",
				ZoneCount: 2,
			},
			Edge: plan.NetworkEdge{Enabled: true},
		},
	}
	stateProj := &state.Project{
		ID: "prj-dryrun",
		Provider: state.ProjectProvider{
			AWS: &state.ProviderAWS{
				Storage: state.Storage{BucketName: bucket},
			},
		},
		Network: state.Network{
			Status: state.NetworkStatusReady,
			AWS: &state.NetworkAWS{
				Foundation: state.NetworkAWSFoundation{
					Readiness: state.NetworkFoundationReadiness{PublicRouting: state.PublicRoutingReady},
					VPC:       state.NetworkVPC{ID: "vpc-1"},
				},
				Edge: state.NetworkAWSEdge{
					LoadBalancer: &state.NetworkLoadBalancer{DNSName: "alb.example.elb.amazonaws.com"},
				},
			},
		},
		Images: []state.Image{{
			Component: state.Component{ID: "img-dryrun"},
			Status:    state.ImageStatusReady,
			Build: state.ImageBuild{
				Destination: state.ImageDestination{
					AMIID:       "ami-dryrun",
					Fingerprint: "sha256:dryrun",
				},
			},
		}},
	}

	o, err := NewOrchestrator(planProj, stateProj)
	if err != nil {
		t.Fatal(err)
	}

	execPlan, err := o.BuildExecutionPlan(planner.ExecutionPlanOptions{
		Mode: planner.PlanModeLocal,
	})
	if err != nil {
		t.Fatal(err)
	}
	o.ExecutionPlan = execPlan

	var buf bytes.Buffer
	o.SetRenderer(render.NewRendererWithWriter(&buf).WithInteractive(false))

	beforeState := snapshotOrchestratorState(o)
	if err := o.SimulateDeployPlan(context.Background()); err != nil {
		t.Fatal(err)
	}
	afterState := snapshotOrchestratorState(o)

	if beforeState != afterState {
		t.Fatalf("orchestrator state changed during dry run:\nbefore: %s\nafter:  %s", beforeState, afterState)
	}

	out := buf.String()
	if got := strings.Count(out, "Syncing 1 Service Auth Manifest"); got != 1 {
		t.Fatalf("service create should simulate one pre-service auth sync, got %d:\n%s", got, out)
	}
	if strings.Index(out, "Syncing 1 Service Auth Manifest") > strings.Index(out, "Deploying Service") {
		t.Fatalf("auth manifest must be synced before service startup:\n%s", out)
	}
	for _, want := range []string{
		"Dry run",
		"Deploying Service",
		"Service inference deployed",
		"Deployment complete",
	} {
		if !strings.Contains(out, want) {
			t.Fatalf("output missing %q:\n%s", want, out)
		}
	}

	var serviceOp *planner.Operation
	for i := range execPlan.Operations {
		op := execPlan.Operations[i]
		if op.ComponentType == common.ComponentKindService && op.Action == common.ActionCreate {
			serviceOp = &op
			break
		}
	}
	if serviceOp == nil {
		t.Fatal("execution plan missing service create operation")
	}
	for _, step := range planformat.SubstepsForOperation(*serviceOp, planformat.SubstepsOptions{Diff: execPlan.Diff}) {
		if step.Display == "" {
			continue
		}
		progress := strings.TrimSuffix(clioutput.StepProgressLabel(step.Display), clioutput.ProgressEllipsis)
		if progress == "" || !strings.Contains(out, progress) {
			t.Fatalf("dry run missing plan substep %q:\n%s", step.Display, out)
		}
	}
}

func TestSimulateDeployPlan_ServiceUpdateScaleToZero(t *testing.T) {
	enabled := true
	planProj := &plan.Project{
		ID: "prj-dryrun",
		Provider: plan.Provider{
			AWS: &plan.ProviderAWS{Region: "us-west-2"},
		},
		Services: []plan.Service{{
			Component: plan.Component{
				ID:       "srv-scale",
				Name:     "tiny-s",
				OnDeploy: common.ActionUpdate,
			},
			ImageID:      "img-1",
			InstanceType: "g5.xlarge",
			GPU:          qualifiedDryRunGPU(),
			Architecture: "x86_64",
			Accelerator:  plan.ImageAcceleratorNVIDIA,
			Scaling:      plan.ServiceScaling{MinInstances: 0, MaxInstances: 0},
		}},
		Images: []plan.Image{{
			Component:    plan.Component{ID: "img-1", Name: "bundle"},
			ModelID:      "mdl-1",
			InstanceType: "g5.xlarge",
			Resolved:     qualifiedDryRunImageResolution("sha256:scale"),
		}},
		Network: plan.Network{
			Foundation: plan.NetworkFoundation{Enabled: &enabled, Cidr: "10.77.0.0/16", ZoneCount: 2},
			Edge:       plan.NetworkEdge{Enabled: true},
		},
	}
	stateProj := &state.Project{
		ID: "prj-dryrun",
		Provider: state.ProjectProvider{
			AWS: &state.ProviderAWS{Storage: state.Storage{BucketName: "bucket"}},
		},
		Network: state.Network{
			Status: state.NetworkStatusReady,
			AWS: &state.NetworkAWS{
				Foundation: state.NetworkAWSFoundation{
					Readiness: state.NetworkFoundationReadiness{PublicRouting: state.PublicRoutingReady},
					VPC:       state.NetworkVPC{ID: "vpc-1"},
				},
				Edge: state.NetworkAWSEdge{
					LoadBalancer: &state.NetworkLoadBalancer{DNSName: "alb.example.elb.amazonaws.com"},
				},
			},
		},
		Services: []state.Service{{
			Component: state.Component{ID: "srv-scale", Name: "tiny-s"},
			Status:    state.ServiceStatusActive,
			AWS: &state.ServiceAWS{
				ReconciledLogging: &state.ServiceReconciledLogging{UsageEnabled: true, UsageRetentionDays: 7},
				ReconciledScaling: &state.ServiceReconciledScaling{
					MinInstances: 1,
					MaxInstances: 1,
				},
				DeployJournal: &state.AWSDeployJournal{
					Resources: map[string]state.AWSDeployResource{
						types.ResourceKeyServiceASG: {Name: "asg-tiny"},
					},
				},
			},
		}},
		Images: []state.Image{{
			Component: state.Component{ID: "img-1"},
			Status:    state.ImageStatusReady,
			Build: state.ImageBuild{
				Destination: state.ImageDestination{
					AMIID:       "ami-scale",
					Fingerprint: "sha256:scale",
				},
			},
		}},
	}

	o, err := NewOrchestrator(planProj, stateProj)
	if err != nil {
		t.Fatal(err)
	}
	execPlan, err := o.BuildExecutionPlan(planner.ExecutionPlanOptions{
		Mode: planner.PlanModeLocal,
	})
	if err != nil {
		t.Fatal(err)
	}
	o.ExecutionPlan = execPlan

	var buf bytes.Buffer
	o.SetRenderer(render.NewRendererWithWriter(&buf).WithInteractive(false))

	if err := o.SimulateDeployPlan(context.Background()); err != nil {
		t.Fatal(err)
	}

	out := buf.String()
	if strings.Contains(out, "Syncing ") && strings.Contains(out, "auth manifest") {
		t.Fatalf("scale-to-zero dry run must not sync auth manifests:\n%s", out)
	}
	capacityProgress := strings.TrimSuffix(clioutput.StepProgressLabel("Update auto-scaling group capacity"), clioutput.ProgressEllipsis)
	if capacityProgress == "" || !strings.Contains(out, capacityProgress) {
		t.Fatalf("expected ASG capacity step, got:\n%s", out)
	}
	serviceSection := out
	if idx := strings.Index(out, "Updating Service:"); idx >= 0 {
		serviceSection = out[idx:]
	}
	for _, unexpected := range []string{
		"Creating IAM role",
		"Creating target group",
		"Waiting for EC2 instance",
		"Waiting for inference server",
	} {
		if strings.Contains(serviceSection, unexpected) {
			t.Fatalf("dry run must not simulate skipped service step %q:\n%s", unexpected, out)
		}
	}
}

func TestSimulateDeployPlan_DeferredKeyWhenEndpointWaiting(t *testing.T) {
	enabled := true
	planProj := &plan.Project{
		ID: "prj-dryrun",
		Provider: plan.Provider{
			AWS: &plan.ProviderAWS{Region: "us-west-2"},
		},
		Endpoints: []plan.Endpoint{{
			Component: plan.Component{
				ID:       "ept-wait",
				Name:     "secure-api",
				OnDeploy: common.ActionCreate,
			},
			Hostname:  "api.example.com",
			ServiceID: "srv-1",
		}},
		Keys: []plan.Key{{
			Component: plan.Component{
				ID:       "key-wait",
				Name:     "prod",
				OnDeploy: common.ActionCreate,
			},
			EndpointID: "ept-wait",
		}},
		Network: plan.Network{
			Foundation: plan.NetworkFoundation{Enabled: &enabled, Cidr: "10.0.0.0/16", ZoneCount: 2},
			Edge:       plan.NetworkEdge{Enabled: true},
		},
	}
	stateProj := &state.Project{
		ID: "prj-dryrun",
		Provider: state.ProjectProvider{
			AWS: &state.ProviderAWS{Storage: state.Storage{BucketName: "bucket"}},
		},
		Network: state.Network{
			Status: state.NetworkStatusReady,
			AWS: &state.NetworkAWS{
				Foundation: state.NetworkAWSFoundation{
					Readiness: state.NetworkFoundationReadiness{PublicRouting: state.PublicRoutingReady},
					VPC:       state.NetworkVPC{ID: "vpc-1"},
				},
				Edge: state.NetworkAWSEdge{
					LoadBalancer: &state.NetworkLoadBalancer{DNSName: "alb.example.elb.amazonaws.com"},
				},
			},
		},
		Endpoints: []state.Endpoint{{
			Component: state.Component{ID: "ept-wait", Name: "secure-api"},
			Status:    state.EndpointStatusWaiting,
			WaitingOn: state.EndpointWaitingOnDNSValidation,
		}},
		Services: []state.Service{{
			Component: state.Component{ID: "srv-1"},
			Status:    state.ServiceStatusActive,
		}},
	}

	o, err := NewOrchestrator(planProj, stateProj)
	if err != nil {
		t.Fatal(err)
	}
	execPlan, err := o.BuildExecutionPlan(planner.ExecutionPlanOptions{
		Mode: planner.PlanModeLocal,
	})
	if err != nil {
		t.Fatal(err)
	}
	o.ExecutionPlan = execPlan

	var buf bytes.Buffer
	o.SetRenderer(render.NewRendererWithWriter(&buf).WithInteractive(false))

	if err := o.SimulateDeployPlan(context.Background()); err != nil {
		t.Fatal(err)
	}

	out := buf.String()
	if !strings.Contains(out, "Key prod deferred") {
		t.Fatalf("expected deferred key message, got:\n%s", out)
	}
	if !strings.Contains(out, "pending actions") {
		t.Fatalf("expected pending actions footer, got:\n%s", out)
	}
}

func TestSimulateDeployPlan_ModelStagingBatch(t *testing.T) {
	enabled := true
	planProj := &plan.Project{
		ID: "prj-dryrun",
		Provider: plan.Provider{
			AWS: &plan.ProviderAWS{Region: "us-west-2"},
		},
		Models: []plan.Model{{
			Component: plan.Component{
				ID:       "mdl-1",
				Name:     "tiny",
				OnDeploy: common.ActionCreate,
			},
			Ref: "org/model",
		}},
		Network: plan.Network{
			Foundation: plan.NetworkFoundation{Enabled: &enabled, Cidr: "10.0.0.0/16", ZoneCount: 2},
		},
	}
	stateProj := &state.Project{
		ID: "prj-dryrun",
		Provider: state.ProjectProvider{
			AWS: &state.ProviderAWS{Storage: state.Storage{BucketName: "bucket"}},
		},
		Network: state.Network{
			Status: state.NetworkStatusFoundationReady,
			AWS: &state.NetworkAWS{
				Foundation: state.NetworkAWSFoundation{
					Readiness: state.NetworkFoundationReadiness{PublicRouting: state.PublicRoutingReady},
					VPC:       state.NetworkVPC{ID: "vpc-1"},
				},
			},
		},
	}

	o, err := NewOrchestrator(planProj, stateProj)
	if err != nil {
		t.Fatal(err)
	}
	execPlan, err := o.BuildExecutionPlan(planner.ExecutionPlanOptions{
		Mode: planner.PlanModeLocal,
	})
	if err != nil {
		t.Fatal(err)
	}
	o.ExecutionPlan = execPlan

	var buf bytes.Buffer
	o.SetRenderer(render.NewRendererWithWriter(&buf).WithInteractive(false))

	if err := o.SimulateDeployPlan(context.Background()); err != nil {
		t.Fatal(err)
	}

	out := buf.String()
	for _, want := range []string{
		"Staging Models",
		"Adding tiny (mdl-1) to model staging queue",
		"Launching Ephemeral Worker",
		"Ensuring staging worker IAM…",
		"Ensuring staging worker security group…",
		"Launching ephemeral EC2 instance…",
		"[✓] Model staging worker launched",
		"dry-run",
		"RUNNING",
		"tiny",
		"SUCCEEDED",
		"Model staging complete",
	} {
		if !strings.Contains(out, want) {
			t.Fatalf("output missing %q:\n%s", want, out)
		}
	}
}

func TestSimulateDeployPlan_ModelAndImageBuildWatch(t *testing.T) {
	enabled := true
	planProj := &plan.Project{
		ID: "prj-dryrun",
		Provider: plan.Provider{
			AWS: &plan.ProviderAWS{Region: "us-west-2"},
		},
		Models: []plan.Model{{
			Component: plan.Component{ID: "mdl-1", Name: "tinyll", OnDeploy: common.ActionCreate},
			Ref:       "org/model",
		}},
		Images: []plan.Image{{
			Component:    plan.Component{ID: "img-1", Name: "bundle", OnDeploy: common.ActionCreate},
			ModelID:      "mdl-1",
			InstanceType: "g5.xlarge",
			Resolved:     qualifiedDryRunImageResolution("sha256:abc"),
		}},
		Network: plan.Network{
			Foundation: plan.NetworkFoundation{Enabled: &enabled, Cidr: "10.0.0.0/16", ZoneCount: 2},
		},
	}
	stateProj := &state.Project{
		ID: "prj-dryrun",
		Provider: state.ProjectProvider{
			AWS: &state.ProviderAWS{Storage: state.Storage{BucketName: "bucket"}},
		},
		Network: state.Network{
			Status: state.NetworkStatusFoundationReady,
			AWS: &state.NetworkAWS{
				Foundation: state.NetworkAWSFoundation{
					Readiness: state.NetworkFoundationReadiness{PublicRouting: state.PublicRoutingReady},
					VPC:       state.NetworkVPC{ID: "vpc-1"},
				},
			},
		},
	}

	o, err := NewOrchestrator(planProj, stateProj)
	if err != nil {
		t.Fatal(err)
	}
	execPlan, err := o.BuildExecutionPlan(planner.ExecutionPlanOptions{
		Mode: planner.PlanModeLocal,
	})
	if err != nil {
		t.Fatal(err)
	}
	o.ExecutionPlan = execPlan

	var buf bytes.Buffer
	o.SetRenderer(render.NewRendererWithWriter(&buf).WithInteractive(false))

	if err := o.SimulateDeployPlan(context.Background()); err != nil {
		t.Fatal(err)
	}

	out := buf.String()
	for _, want := range []string{
		"Staging Models",
		"Building Images",
		"tinyll",
		"SUCCEEDED",
		"Completed image build: bundle (img-1)",
	} {
		if !strings.Contains(out, want) {
			t.Fatalf("output missing %q:\n%s", want, out)
		}
	}
}

func snapshotOrchestratorState(o *Orchestrator) string {
	if o == nil || o.StateProject == nil {
		return ""
	}
	networkStatus := ""
	bucket := ""
	networkStatus = string(o.StateProject.Network.Status)
	if o.StateProject.Provider.AWS != nil {
		bucket = o.StateProject.Provider.AWS.Storage.BucketName
	}
	return networkStatus + "|" + bucket
}

func qualifiedDryRunGPU() *plan.ImageGPU {
	return &plan.ImageGPU{InstanceType: "g5.xlarge", Model: "A10G", Count: 1, MemoryMiB: 22888, VCPU: 4}
}

func qualifiedDryRunImageResolution(fingerprint string) *plan.ImageResolution {
	return &plan.ImageResolution{
		Runtime:      plan.ImageRuntimeSnapshot{Type: plan.RuntimeTypeVLLM, Digest: "sha256:runtime"},
		GPU:          qualifiedDryRunGPU(),
		Architecture: "x86_64",
		Accelerator:  plan.ImageAcceleratorNVIDIA,
		Fingerprint:  fingerprint,
	}
}

func TestSimulateDeployPlan_EndpointServiceRetargetSyncsAuthAfter(t *testing.T) {
	const tgOld = "arn:aws:elasticloadbalancing:us-west-2:123:targetgroup/old/abc"
	const tgNew = "arn:aws:elasticloadbalancing:us-west-2:123:targetgroup/new/def"
	enabled := true
	planProj := &plan.Project{
		ID: "prj-dryrun",
		Provider: plan.Provider{
			AWS: &plan.ProviderAWS{Region: "us-west-2"},
		},
		Services: []plan.Service{
			{Component: plan.Component{ID: "srv-old", Name: "api-v1"}, ImageID: "img-1", InstanceType: "g5.xlarge"},
			{Component: plan.Component{ID: "srv-new", Name: "api-v2"}, ImageID: "img-2", InstanceType: "g5.xlarge"},
		},
		Images: []plan.Image{
			{Component: plan.Component{ID: "img-1", Name: "bundle-v1"}, ModelID: "mdl-1", InstanceType: "g5.xlarge", Resolved: &plan.ImageResolution{Fingerprint: "sha256:v1"}},
			{Component: plan.Component{ID: "img-2", Name: "bundle-v2"}, ModelID: "mdl-1", InstanceType: "g5.xlarge", Resolved: &plan.ImageResolution{Fingerprint: "sha256:v2"}},
		},
		Endpoints: []plan.Endpoint{{
			Component: plan.Component{
				ID:       "ept-1",
				Name:     "public",
				OnDeploy: common.ActionUpdate,
			},
			ServiceID: "srv-new",
		}},
		Network: plan.Network{
			Foundation: plan.NetworkFoundation{Enabled: &enabled, Cidr: "10.77.0.0/16", ZoneCount: 2},
			Edge:       plan.NetworkEdge{Enabled: true},
		},
	}
	stateProj := &state.Project{
		ID: "prj-dryrun",
		Provider: state.ProjectProvider{
			AWS: &state.ProviderAWS{Storage: state.Storage{BucketName: "bucket"}},
		},
		Network: state.Network{
			Status: state.NetworkStatusReady,
			AWS: &state.NetworkAWS{
				Foundation: state.NetworkAWSFoundation{
					Readiness: state.NetworkFoundationReadiness{PublicRouting: state.PublicRoutingReady},
					VPC:       state.NetworkVPC{ID: "vpc-1"},
				},
				Edge: state.NetworkAWSEdge{
					LoadBalancer: &state.NetworkLoadBalancer{DNSName: "alb.example.elb.amazonaws.com"},
				},
			},
		},
		Services: []state.Service{
			{
				Component: state.Component{ID: "srv-old", Name: "api-v1"},
				Status:    state.ServiceStatusActive,
				AWS: &state.ServiceAWS{
					DeployJournal: &state.AWSDeployJournal{
						Resources: map[string]state.AWSDeployResource{
							types.ResourceKeyServiceTG: {ARN: tgOld},
						},
					},
				},
			},
			{
				Component: state.Component{ID: "srv-new", Name: "api-v2"},
				Status:    state.ServiceStatusActive,
				AWS: &state.ServiceAWS{
					DeployJournal: &state.AWSDeployJournal{
						Resources: map[string]state.AWSDeployResource{
							types.ResourceKeyServiceTG: {ARN: tgNew},
						},
					},
				},
			},
		},
		Endpoints: []state.Endpoint{{
			Component: state.Component{ID: "ept-1", Name: "public"},
			Status:    state.EndpointStatusActive,
			AWS: &state.EndpointAWS{
				TargetGroupARN:  tgOld,
				TargetHostname:  "alb.example.elb.amazonaws.com",
				URL:             "http://alb.example.elb.amazonaws.com",
				ListenerRuleARN: "arn:aws:elasticloadbalancing:us-west-2:123:listener-rule/app/abc/def",
			},
		}},
		Images: []state.Image{
			{Component: state.Component{ID: "img-1"}, Status: state.ImageStatusReady, Build: state.ImageBuild{Destination: state.ImageDestination{AMIID: "ami-v1", Fingerprint: "sha256:v1"}}},
			{Component: state.Component{ID: "img-2"}, Status: state.ImageStatusReady, Build: state.ImageBuild{Destination: state.ImageDestination{AMIID: "ami-v2", Fingerprint: "sha256:v2"}}},
		},
	}

	o, err := NewOrchestrator(planProj, stateProj)
	if err != nil {
		t.Fatal(err)
	}
	execPlan, err := o.BuildExecutionPlan(planner.ExecutionPlanOptions{
		Mode: planner.PlanModeLocal,
	})
	if err != nil {
		t.Fatal(err)
	}
	o.ExecutionPlan = execPlan

	var buf bytes.Buffer
	o.SetRenderer(render.NewRendererWithWriter(&buf).WithInteractive(false))

	if err := o.SimulateDeployPlan(context.Background()); err != nil {
		t.Fatal(err)
	}

	var endpointOp *planner.Operation
	for i := range execPlan.Operations {
		op := &execPlan.Operations[i]
		if op.ComponentType == common.ComponentKindEndpoint && op.ComponentID == "ept-1" {
			endpointOp = op
			break
		}
	}
	if endpointOp == nil {
		t.Fatal("expected endpoint update operation")
	}
	if endpointOp.Action != common.ActionUpdate || endpointOp.Rewire {
		t.Fatalf("want endpoint retarget as a plain UPDATE, got %+v", *endpointOp)
	}

	out := buf.String()
	if !strings.Contains(out, "Syncing 2 Service Auth Manifests") {
		t.Fatalf("expected post-endpoint auth manifest sync for both services:\n%s", out)
	}
}

func TestSimulateDeployPlan_ImageBuildStepsFollowAuthUpload(t *testing.T) {
	enabled := true
	planProj := &plan.Project{
		ID: "prj-dryrun",
		Provider: plan.Provider{
			AWS: &plan.ProviderAWS{Region: "us-west-2"},
		},
		Credentials: plan.Credentials{
			DockerHub: plan.DockerHubCredentials{
				OnDeploy: common.ActionCreate,
				Username: "alice",
			},
		},
		Images: []plan.Image{
			{
				Component:    plan.Component{ID: "img-1", Name: "q1gb-img", OnDeploy: common.ActionCreate},
				ModelID:      "mdl-1",
				InstanceType: "g5.xlarge",
				Resolved:     qualifiedDryRunImageResolution("sha256:q1"),
			},
			{
				Component:    plan.Component{ID: "img-2", Name: "q2-img", OnDeploy: common.ActionCreate},
				ModelID:      "mdl-2",
				InstanceType: "g5.xlarge",
				Resolved:     qualifiedDryRunImageResolution("sha256:q2"),
			},
		},
		Network: plan.Network{
			Foundation: plan.NetworkFoundation{Enabled: &enabled, Cidr: "10.0.0.0/16", ZoneCount: 2},
		},
	}
	stateProj := &state.Project{
		ID: "prj-dryrun",
		Provider: state.ProjectProvider{
			AWS: &state.ProviderAWS{Storage: state.Storage{BucketName: "bucket"}},
		},
		Network: state.Network{
			Status: state.NetworkStatusFoundationReady,
			AWS: &state.NetworkAWS{
				Foundation: state.NetworkAWSFoundation{
					Readiness: state.NetworkFoundationReadiness{PublicRouting: state.PublicRoutingReady},
					VPC:       state.NetworkVPC{ID: "vpc-1"},
				},
			},
		},
	}

	o, err := NewOrchestrator(planProj, stateProj)
	if err != nil {
		t.Fatal(err)
	}
	execPlan, err := o.BuildExecutionPlan(planner.ExecutionPlanOptions{
		Mode: planner.PlanModeLocal,
	})
	if err != nil {
		t.Fatal(err)
	}
	o.ExecutionPlan = execPlan

	var buf bytes.Buffer
	o.SetRenderer(render.NewRendererWithWriter(&buf).WithInteractive(false))
	if err := o.SimulateDeployPlan(context.Background()); err != nil {
		t.Fatal(err)
	}

	out := buf.String()
	cred := strings.Index(out, "Deploying Docker Hub Credentials")
	store := strings.Index(out, "Store Docker Hub credentials in Secrets Manager")
	auth := strings.Index(out, "Staging Auth Sidecar Binaries")
	upload := strings.Index(out, "Uploading lvx-auth-amd64")
	building := strings.Index(out, "Building Images")
	first := strings.Index(out, "q1gb-img (img-1): Launching ephemeral build worker")
	second := strings.Index(out, "q2-img (img-2): Launching ephemeral build worker")
	for _, label := range []string{"Staging Auth Sidecar Binaries", "Uploading lvx-auth-amd64"} {
		if strings.Count(out, label) != 1 {
			t.Fatalf("expected %q once:\n%s", label, out)
		}
	}
	if strings.Contains(out, "lvx-auth-arm64") {
		t.Fatalf("unexpected arm64 upload for x86_64 image builds:\n%s", out)
	}
	if cred < 0 || store < cred || auth < store || upload < auth || building < upload || first < building || second < first {
		t.Fatalf("dry-run phase order:\ncred=%d store=%d auth=%d upload=%d building=%d first=%d second=%d\n%s",
			cred, store, auth, upload, building, first, second, out)
	}
	for _, line := range strings.Split(out, "\n") {
		if strings.Contains(line, "Launching ephemeral build worker") && !strings.Contains(line, "(img-") {
			t.Fatalf("image build step missing name and id:\n%s", line)
		}
	}
}

func TestSimulateDeployPlan_ResumeDoesNotStageAuthBinaries(t *testing.T) {
	image := plan.Image{Component: plan.Component{ID: "img-active"}}
	deployed := runningImageBuild(image.ID)
	project := &types.Project{Assets: types.ProjectAssets{Images: []plan.Image{image}, StateImages: []state.Image{deployed}}}
	execPlan, err := planner.BuildExecutionPlan(project, project, planner.ExecutionPlanOptions{Mode: planner.PlanModeLocal})
	if err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	o := &Orchestrator{
		ResumeMode: true, Project: project, StateProject: testObserved(project), ExecutionPlan: execPlan,
		renderer: render.NewRendererWithWriter(&buf).WithInteractive(false),
	}
	attachTestWorkspace(o, nil)
	if err := o.SimulateDeployPlan(context.Background()); err != nil {
		t.Fatal(err)
	}
	if out := buf.String(); strings.Contains(out, "Staging Auth Sidecar Binaries") || strings.Contains(out, "Uploading lvx-auth-") {
		t.Fatalf("watch-only resume staged auth binaries:\n%s", out)
	}
}

func TestShouldSimulateAuthSyncAfterDeploy_EndpointUpdateOnly(t *testing.T) {
	o := &Orchestrator{
		ExecutionPlan: &planner.ExecutionPlan{
			Diff: &planner.DiffResult{
				Endpoints: planner.EndpointDiff{
					ToUpdate: []types.Endpoint{{ID: "ept-1"}},
				},
			},
		},
		Project: &types.Project{},
	}
	if !o.shouldSimulateAuthSyncAfterDeploy() {
		t.Fatal("endpoint UPDATE should schedule auth sync after deploy")
	}
}

func TestSimulateDeployPlan_StandaloneAuthManifestReconciliation(t *testing.T) {
	project := &types.Project{Services: []types.Service{{ID: "srv-1"}}}
	execPlan := &planner.ExecutionPlan{
		Diff: &planner.DiffResult{
			Plan:          project,
			State:         &types.Project{StateProvider: state.ProjectProvider{AWS: &state.ProviderAWS{Storage: state.Storage{BucketName: "bucket"}}}},
			AuthManifests: planner.AuthManifestDiff{ServiceIDs: []string{"srv-1"}, Standalone: true},
		},
		Operations: []planner.Operation{{
			Phase:         pipeline.AuthAfterDeploy,
			Action:        common.ActionUpdate,
			ComponentType: common.ComponentKindAuthManifest,
			ComponentID:   planner.AuthManifestsComponentID,
		}, {
			Phase:         pipeline.ProjectDelete,
			Action:        common.ActionDelete,
			ComponentType: common.ComponentKindProject,
			ComponentID:   planner.ProjectComponentID,
		}},
	}
	var buf bytes.Buffer
	o := &Orchestrator{
		Project:       project,
		StateProject:  testObserved(execPlan.Diff.State),
		ExecutionPlan: execPlan,
		renderer:      render.NewRendererWithWriter(&buf).WithInteractive(false),
	}
	attachTestWorkspace(o, nil)
	if err := o.SimulateDeployPlan(context.Background()); err != nil {
		t.Fatal(err)
	}
	if out := buf.String(); strings.Index(out, "Syncing 1 Service Auth Manifest") < 0 || strings.Index(out, "Deleting Project Shell") < strings.Index(out, "Syncing 1 Service Auth Manifest") {
		t.Fatalf("auth reconciliation must precede shell deletion:\n%s", out)
	}
}
