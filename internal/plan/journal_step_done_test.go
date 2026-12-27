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

package plan

import (
	"strings"
	"testing"

	"lvx-deploy/internal/clioutput/styles"
	"lvx-deploy/internal/planner"
	"lvx-deploy/internal/types"
	"lvx-deploy/internal/types/common"
	"lvx-deploy/internal/types/state"
)

func TestStepCheckbox_CompactNetworkJournal(t *testing.T) {
	net := &types.Network{}
	diff := &planner.DiffResult{
		Plan: &types.Project{ID: "prj-test"},
		State: &types.Project{
			ID: "prj-test",
			Network: &types.Network{
				State: types.NetworkState{
					Status: types.NetworkStatusFoundationReady,
					AWS: &types.NetworkStateAWS{
						Foundation: types.NetworkStateAWSFoundation{
							VPC: types.NetworkStateAWSVPC{ID: "vpc-1"},
						},
					},
				},
			},
		},
	}
	f := &Formatter{
		diff: diff,
		sty:  styles.New(false),
	}
	journal := &state.AWSDeployJournal{
		Version:   1,
		Operation: state.OperationCreate,
		Status:    state.StatusSuccess,
		Resources: map[string]state.AWSDeployResource{
			types.ResourceKeyIGW: {ID: "igw-1"},
		},
	}
	diff.State.Network.State.SetAWSDeployJournal(journal)
	op := planner.Operation{
		Action:        common.ActionCreate,
		ComponentType: common.ComponentKindNetwork,
		Component:     net,
	}

	if got := f.stepCheckbox(op, journal, types.StepAWSCreateVPC); got != "[✓]" {
		t.Fatalf("VPC checkbox = %q", got)
	}
	if got := f.stepCheckbox(op, journal, types.StepAWSCreateIGW); got != "[✓]" {
		t.Fatalf("IGW checkbox = %q", got)
	}
	if got := f.stepCheckbox(op, journal, types.StepAWSCreateALB); got != "•" {
		t.Fatalf("ALB checkbox = %q", got)
	}
}

func TestStepCheckbox_CompactEndpointJournal(t *testing.T) {
	diff := &planner.DiffResult{
		Plan: &types.Project{ID: "prj-test"},
		State: &types.Project{
			ID: "prj-test",
			Endpoints: []types.Endpoint{{
				ID:   "ept-test",
				Plan: types.EndpointConfig{Name: "api"},
				State: state.Endpoint{
					Status: state.EndpointStatusActive,
					AWS: &state.EndpointAWS{
						URL:             "https://example.com/v1",
						ListenerRuleARN: "arn:rule",
					},
				},
			}},
		},
	}
	f := &Formatter{diff: diff, sty: styles.New(false)}
	journal := &state.AWSDeployJournal{
		Status: state.StatusSuccess,
		Resources: map[string]state.AWSDeployResource{
			types.ResourceKeyEndpointListenerRule: {ARN: "arn:rule"},
		},
	}
	op := planner.Operation{
		Action:        common.ActionCreate,
		ComponentType: common.ComponentKindEndpoint,
		ComponentID:   "ept-test",
	}

	got := f.formatOrderOfOperationsFromOp(op, journal)
	if !strings.Contains(got, "[✓] Create ALB listener rule") {
		t.Fatalf("expected done listener rule checkbox:\n%s", got)
	}
}

func TestStepCheckbox_CompactKeyJournal(t *testing.T) {
	diff := &planner.DiffResult{
		Plan: &types.Project{ID: "prj-test"},
		State: &types.Project{
			ID: "prj-test",
			Keys: []types.Key{{
				ID:   "key-test",
				Plan: types.KeyConfig{Name: "dev", EndpointID: "ept-test"},
				State: state.Key{
					Status: state.KeyStatusActive,
					AWS: &state.KeyAWS{
						SecretARN: "arn:secret",
					},
				},
			}},
		},
	}
	f := &Formatter{diff: diff, sty: styles.New(false)}
	journal := &state.AWSDeployJournal{
		Status: state.StatusSuccess,
		Resources: map[string]state.AWSDeployResource{
			types.ResourceKeyKeySecret: {ARN: "arn:secret"},
		},
	}
	op := planner.Operation{
		Action:        common.ActionCreate,
		ComponentType: common.ComponentKindKey,
		ComponentID:   "key-test",
		ComponentName: "dev",
	}

	got := f.formatOrderOfOperationsFromOp(op, journal)
	if !strings.Contains(got, "[✓] Store API key in Secrets Manager") {
		t.Fatalf("expected done secret checkbox:\n%s", got)
	}
}

func (f *Formatter) formatOrderOfOperationsFromOp(op planner.Operation, journal *state.AWSDeployJournal) string {
	op.Number = 1
	op.Total = 1
	f.verbose = true
	f.operations = []planner.Operation{op}
	switch op.ComponentType {
	case common.ComponentKindEndpoint:
		for i := range f.diff.State.Endpoints {
			if f.diff.State.Endpoints[i].ID == op.ComponentID {
				if f.diff.State.Endpoints[i].State.AWS == nil {
					f.diff.State.Endpoints[i].State.AWS = &state.EndpointAWS{}
				}
				f.diff.State.Endpoints[i].State.AWS.DeployJournal = journal
			}
		}
	case common.ComponentKindKey:
		for i := range f.diff.State.Keys {
			if f.diff.State.Keys[i].ID == op.ComponentID {
				if f.diff.State.Keys[i].State.AWS == nil {
					f.diff.State.Keys[i].State.AWS = &state.KeyAWS{}
				}
				f.diff.State.Keys[i].State.AWS.DeployJournal = journal
			}
		}
	}
	return f.formatOrderOfOperations()
}

func TestStepCheckbox_ModelDeleteJournalInfersCompletedStep(t *testing.T) {
	diff := &planner.DiffResult{
		Plan: &types.Project{ID: "prj-test"},
		State: &types.Project{
			ID: "prj-test",
			Assets: types.ProjectAssets{
				StateModels: []state.Model{{
					Component: state.ComponentIDName("mdl-test1234", "weights"),
					Status:    state.ModelStatusDeleting,
					AWS: &state.ModelAWS{
						DeployJournal: &state.AWSDeployJournal{
							Operation: state.OperationDelete,
							Status:    state.StatusRunning,
							Steps: map[string]state.Step{
								types.StepAWSModelS3Delete: {Status: state.StatusSuccess},
							},
						},
					},
				}},
			},
		},
	}
	f := &Formatter{diff: diff, sty: styles.New(false)}
	op := planner.Operation{
		Action:        common.ActionDelete,
		ComponentType: common.ComponentKindModel,
		ComponentID:   "mdl-test1234",
	}
	journal := diff.State.Assets.StateModels[0].AWS.DeployJournal

	if got := f.stepCheckbox(op, journal, types.StepAWSModelS3Delete); got != "[✓]" {
		t.Fatalf("S3 checkbox = %q, want [✓]", got)
	}
	if got := f.stepCheckbox(op, journal, types.StepAWSModelDeleteComplete); got != "•" {
		t.Fatalf("complete checkbox = %q, want •", got)
	}
}

func TestStepCheckbox_CompactServiceDeleteJournal(t *testing.T) {
	diff := &planner.DiffResult{
		Plan: &types.Project{ID: "prj-test"},
		State: &types.Project{
			ID: "prj-test",
			Services: []types.Service{{
				ID:   "srv-test",
				Plan: types.ServiceConfig{Name: "api"},
				State: types.ServiceState{
					Status: state.ServiceStatusDeleting,
					DeployJournal: &state.AWSDeployJournal{
						Operation: state.OperationDelete,
						Status:    state.StatusRunning,
						Resources: map[string]state.AWSDeployResource{
							types.ResourceKeyServiceLT: {ID: "lt-1"},
						},
					},
				},
			}},
		},
	}
	f := &Formatter{diff: diff, sty: styles.New(false)}
	op := planner.Operation{
		Action:        common.ActionDelete,
		ComponentType: common.ComponentKindService,
		ComponentID:   "srv-test",
	}
	journal := diff.State.Services[0].State.DeployJournal

	if got := f.stepCheckbox(op, journal, types.StepAWSServiceDeleteASG); got != "[✓]" {
		t.Fatalf("ASG checkbox = %q", got)
	}
	if got := f.stepCheckbox(op, journal, types.StepAWSServiceDeleteLT); got != "•" {
		t.Fatalf("LT checkbox = %q", got)
	}
}
