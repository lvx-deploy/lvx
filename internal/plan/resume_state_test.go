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
	"lvx-deploy/internal/types/plan"
	"lvx-deploy/internal/types/state"
)

func TestFormatResumeState_NetworkEdgeDeleteFailed(t *testing.T) {
	f := &Formatter{
		diff: &planner.DiffResult{
			State: &types.Project{
				Network: &types.Network{
					State: types.NetworkState{
						AWS: &types.NetworkStateAWS{
							DeployJournal: &state.AWSDeployJournal{
								Operation:   state.OperationDelete,
								Status:      state.StatusFailed,
								CurrentStep: types.StepAWSDeleteSecurityGroups,
								Error:       "delete security groups failed",
								Resources: map[string]state.AWSDeployResource{
									types.ResourceKeySecGroupALB: {
										ID:     "sg-alb",
										Kind:   "security_group",
										Status: state.ResourceStatusPresent,
									},
									types.ResourceKeyVPC: {
										ID:     "vpc-1",
										Kind:   "vpc",
										Status: state.ResourceStatusPresent,
									},
								},
							},
						},
					},
				},
			},
		},
		sty: styles.New(false),
	}

	got := f.formatResumeState()
	if !strings.Contains(got, "Network - delete failed") {
		t.Fatalf("expected delete failed header:\n%s", got)
	}
	if strings.Contains(got, "create failed") {
		t.Fatalf("unexpected create failed label:\n%s", got)
	}
	if !strings.Contains(got, "Resources pending deletion:") {
		t.Fatalf("expected pending deletion heading:\n%s", got)
	}
	if strings.Contains(got, "Resources preserved:") || strings.Contains(got, "Resources remaining:") {
		t.Fatalf("unexpected resource heading for delete:\n%s", got)
	}
	if strings.Contains(got, "[✓]") {
		t.Fatalf("delete resume must not use success checkmarks:\n%s", got)
	}
	if !strings.Contains(got, "•") {
		t.Fatalf("expected bulleted resource lines:\n%s", got)
	}
	if !strings.Contains(got, "failed\n\n    Resources pending deletion:") {
		t.Fatalf("expected blank line after error before resources:\n%s", got)
	}
	if strings.Contains(got, "vpc") {
		t.Fatalf("foundation VPC should not appear in edge-delete resume list:\n%s", got)
	}
	if strings.Contains(got, "continue from the last checkpoint") {
		t.Fatalf("duplicate deploy hint should not appear in resume block:\n%s", got)
	}
}

func TestFormatResumeState_NetworkEdgeDeleteFailed_IncompleteCreateJournal(t *testing.T) {
	f := &Formatter{
		diff: &planner.DiffResult{
			State: &types.Project{
				Network: &types.Network{
					State: types.NetworkState{
						AWS: &types.NetworkStateAWS{
							DeployJournal: &state.AWSDeployJournal{
								Operation:   state.OperationCreate,
								Status:      state.StatusFailed,
								CurrentStep: types.StepAWSDeleteSecurityGroups,
								Error:       "aws.network.delete_security_groups: dependency violation",
								Resources: map[string]state.AWSDeployResource{
									types.ResourceKeySecGroupALB: {
										ID:     "sg-alb",
										Kind:   "security_group",
										Status: state.ResourceStatusPresent,
									},
									types.ResourceKeyVPC: {
										ID:     "vpc-1",
										Kind:   "vpc",
										Status: state.ResourceStatusPresent,
									},
								},
							},
						},
					},
				},
			},
		},
		sty: styles.New(false),
	}

	got := f.formatResumeState()
	if !strings.Contains(got, "Network - delete failed") {
		t.Fatalf("expected inferred delete header:\n%s", got)
	}
	if strings.Contains(got, "[✓]") {
		t.Fatalf("expected bullets not checkmarks:\n%s", got)
	}
	if !strings.Contains(got, "Resources pending deletion:") {
		t.Fatalf("expected pending deletion heading:\n%s", got)
	}
}

func TestFormatResumeState_NetworkEdgeCreateFailureIsNotLabeledDelete(t *testing.T) {
	f := &Formatter{
		diff: &planner.DiffResult{
			State: &types.Project{
				Network: &types.Network{
					State: types.NetworkState{
						AWS: &types.NetworkStateAWS{
							DeployJournal: &state.AWSDeployJournal{
								Operation:   state.OperationCreate,
								Status:      state.StatusFailed,
								CurrentStep: types.StepAWSCreateNATGateway,
								Error:       "aws.edge.egress.create_nat_gateway: interrupted",
								Resources: map[string]state.AWSDeployResource{
									types.ResourceKeyALB: {
										ARN:    "arn:alb",
										Kind:   "alb",
										Status: state.ResourceStatusPresent,
									},
								},
							},
						},
					},
				},
			},
		},
		sty: styles.New(false),
	}

	got := f.formatResumeState()
	if !strings.Contains(got, "Network - create failed") {
		t.Fatalf("expected create-failed header:\n%s", got)
	}
	if strings.Contains(got, "delete failed") || strings.Contains(got, "Resources pending deletion:") {
		t.Fatalf("create failure must not be described as deletion:\n%s", got)
	}
	if !strings.Contains(got, "Resources preserved:") {
		t.Fatalf("expected preserved-resource heading:\n%s", got)
	}
}

func TestFormatResumeState_EndpointWaitingDNSValidation(t *testing.T) {
	f := &Formatter{
		diff: &planner.DiffResult{
			State: &types.Project{
				Endpoints: []types.Endpoint{{
					ID:   "ept-1",
					Plan: types.EndpointConfig{Name: "api"},
					State: state.Endpoint{
						Status:    state.EndpointStatusWaiting,
						WaitingOn: state.EndpointWaitingOnDNSValidation,
					},
				}},
			},
		},
		sty: styles.New(false),
	}

	got := f.formatResumeState()
	if !strings.Contains(got, "Endpoint API - waiting on DNS validation") {
		t.Fatalf("missing WAITING header:\n%s", got)
	}
	if strings.Contains(got, "ACM validation CNAME") {
		t.Fatalf("deploy hint belongs in document footer, not resume body:\n%s", got)
	}
	if hint := f.planClosingDeployHint(); !strings.Contains(hint, "ACM validation CNAME") {
		t.Fatalf("missing closing deploy hint: %q", hint)
	}
}

func TestFormatResumeState_EndpointWaitingEndpointDNS(t *testing.T) {
	f := &Formatter{
		diff: &planner.DiffResult{
			State: &types.Project{
				Endpoints: []types.Endpoint{{
					ID:   "ept-1",
					Plan: types.EndpointConfig{Name: "api"},
					State: state.Endpoint{
						Status:    state.EndpointStatusWaiting,
						WaitingOn: state.EndpointWaitingOnEndpointDNS,
					},
				}},
			},
		},
		sty: styles.New(false),
	}

	got := f.formatResumeState()
	if !strings.Contains(got, "waiting on endpoint DNS") {
		t.Fatalf("missing WAITING header:\n%s", got)
	}
	if strings.Contains(got, "pointing the hostname at the load balancer") {
		t.Fatalf("deploy hint belongs in document footer:\n%s", got)
	}
	if hint := f.planClosingDeployHint(); !strings.Contains(hint, "pointing the hostname at the load balancer") {
		t.Fatalf("missing closing deploy hint: %q", hint)
	}
}

func TestFormatResumeState_EndpointFailedJournal(t *testing.T) {
	f := &Formatter{
		diff: &planner.DiffResult{
			State: &types.Project{
				Endpoints: []types.Endpoint{{
					ID:   "ept-1",
					Plan: types.EndpointConfig{Name: "api"},
					State: state.Endpoint{
						Status: state.EndpointStatusError,
						AWS: &state.EndpointAWS{
							DeployJournal: &state.AWSDeployJournal{
								Operation:   state.OperationCreate,
								Status:      state.StatusFailed,
								CurrentStep: types.StepAWSEndpointListenerRuleCreate,
								Error:       "boom",
							},
						},
					},
				}},
			},
		},
		sty: styles.New(false),
	}

	got := f.formatResumeState()
	if !strings.Contains(got, "Endpoint api - create failed") {
		t.Fatalf("missing failed journal header:\n%s", got)
	}
	if !strings.Contains(got, "Create ALB listener rule") {
		t.Fatalf("missing step display name:\n%s", got)
	}
	if !strings.Contains(got, "Error: boom") {
		t.Fatalf("missing error:\n%s", got)
	}
}

func TestFormatResumeState_ServiceCreateFailed_PreservedResources(t *testing.T) {
	f := &Formatter{
		diff: &planner.DiffResult{
			State: &types.Project{
				Services: []types.Service{{
					ID:   "srv-zrwkwsny",
					Plan: types.ServiceConfig{Name: "tiny-s"},
					State: types.ServiceState{
						Status: state.ServiceStatusError,
						DeployJournal: &state.AWSDeployJournal{
							Operation:   state.OperationCreate,
							Status:      state.StatusFailed,
							CurrentStep: types.StepAWSServiceWaitReady,
							Error:       "service startup aborted",
							Resources: map[string]state.AWSDeployResource{
								"asg": {
									ID:     "lvx-srv-zrwkwsny",
									Kind:   "asg",
									Status: state.ResourceStatusPresent,
								},
								"iam_role": {
									Kind:   "iam_role",
									Status: state.ResourceStatusPresent,
								},
							},
						},
					},
				}},
			},
		},
		sty: styles.New(false),
	}

	got := f.formatResumeState()
	if !strings.Contains(got, `Service "tiny-s" - create failed`) {
		t.Fatalf("missing failed header:\n%s", got)
	}
	if !strings.Contains(got, "Resources preserved:") {
		t.Fatalf("missing preserved heading:\n%s", got)
	}
	if strings.Contains(got, "[✓]") {
		t.Fatalf("preserved resources must use bullets, not success checkmarks:\n%s", got)
	}
	if !strings.Contains(got, "• asg (lvx-srv-zrwkwsny)") {
		t.Fatalf("missing bulleted asg line:\n%s", got)
	}
	if !strings.Contains(got, "• iam_role") {
		t.Fatalf("missing bulleted iam_role line:\n%s", got)
	}
}

func TestFormatResumeState_ImageBuildFailed(t *testing.T) {
	f := &Formatter{
		diff: &planner.DiffResult{
			Plan: &types.Project{
				Assets: types.ProjectAssets{
					Images: []plan.Image{{
						Component: plan.Component{ID: "img-1", Name: "tinyll"},
					}},
				},
			},
			State: &types.Project{
				Assets: types.ProjectAssets{
					StateImages: []state.Image{{
						Component: state.Component{ID: "img-1", Name: "tinyll"},
						Status:    state.ImageStatusError,
						Build: state.ImageBuild{
							Status: common.StagingTaskStatusFailed,
							Error:  &common.StagingError{Message: "RunInstances failed: InsufficientInstanceCapacity"},
						},
					}},
				},
			},
		},
		sty: styles.New(false),
	}

	got := f.formatResumeState()
	if !strings.Contains(got, `Image "tinyll" (img-1) - build failed`) {
		t.Fatalf("missing failed header:\n%s", got)
	}
	if !strings.Contains(got, "InsufficientInstanceCapacity") {
		t.Fatalf("missing error:\n%s", got)
	}
	if strings.Contains(got, "Run `lvx deploy`") {
		t.Fatalf("retry hint belongs in the document footer, got:\n%s", got)
	}
	if hint := f.planClosingDeployHint(); hint != "Run `lvx deploy` to retry the image build" {
		t.Fatalf("closing hint = %q", hint)
	}
	formatted := f.Format()
	if strings.Contains(formatted, "Run `lvx deploy` to apply these changes") {
		t.Fatalf("generic apply hint repeats the image retry line:\n%s", formatted)
	}
	if !strings.Contains(formatted, "InsufficientInstanceCapacity\n\nRun `lvx deploy` to retry the image build\n") {
		t.Fatalf("retry hint should follow the error after one blank line:\n%s", formatted)
	}
}

func TestFormatResumeState_ImageBuildFailed_PlannedDeleteOmitted(t *testing.T) {
	f := &Formatter{
		diff: &planner.DiffResult{
			Plan: &types.Project{
				Assets: types.ProjectAssets{
					Images: []plan.Image{{
						Component: plan.Component{
							ID:       "img-1",
							Name:     "tinyll",
							OnDeploy: common.ActionDelete,
						},
					}},
				},
			},
			State: &types.Project{
				Assets: types.ProjectAssets{
					StateImages: []state.Image{{
						Component: state.Component{ID: "img-1", Name: "tinyll"},
						Status:    state.ImageStatusError,
						Build: state.ImageBuild{
							Status: common.StagingTaskStatusFailed,
							Error:  &common.StagingError{Message: "RunInstances failed: Unsupported"},
						},
					}},
				},
			},
		},
		sty: styles.New(false),
	}

	if got := f.formatResumeState(); got != "" {
		t.Fatalf("planned delete should omit resume state, got:\n%s", got)
	}
}

func TestFormatResumeState_ImageBuildFailed_FullErrorNotTruncated(t *testing.T) {
	longTail := strings.Repeat("x", 150)
	msg := "RunInstances failed: InsufficientInstanceCapacity in us-west-2a - " + longTail
	f := &Formatter{
		diff: &planner.DiffResult{
			State: &types.Project{
				Assets: types.ProjectAssets{
					StateImages: []state.Image{{
						Component: state.Component{ID: "img-1"},
						Status:    state.ImageStatusError,
						Build: state.ImageBuild{
							Error: &common.StagingError{Message: msg},
						},
					}},
				},
			},
		},
		sty: styles.New(false),
	}
	got := f.formatResumeState()
	if !strings.Contains(got, longTail) {
		t.Fatalf("expected full error text in resume state, got:\n%s", got)
	}
	if strings.Contains(got, longTail[:117]+"...") {
		t.Fatalf("error appears truncated with ellipsis:\n%s", got)
	}
}

func TestFormatResumeState_ImageBuildInProgress(t *testing.T) {
	f := &Formatter{
		diff: &planner.DiffResult{
			State: &types.Project{
				Assets: types.ProjectAssets{
					StateImages: []state.Image{{
						Component: state.Component{ID: "img-2"},
						Status:    state.ImageStatusBuilding,
						Build: state.ImageBuild{
							Status: common.StagingTaskStatusRunning,
							Worker: &common.StagingWorkerSnapshot{InstanceID: "i-abc123"},
						},
					}},
				},
			},
		},
		sty: styles.New(false),
	}

	got := f.formatResumeState()
	if !strings.Contains(got, "Image img-2 - build in progress") {
		t.Fatalf("missing in-progress header:\n%s", got)
	}
	if !strings.Contains(got, "Worker: i-abc123") {
		t.Fatalf("missing worker id:\n%s", got)
	}
	if strings.Contains(got, "Run `lvx deploy`") {
		t.Fatalf("resume hint belongs in the document footer, got:\n%s", got)
	}
	if hint := f.planClosingDeployHint(); !strings.Contains(hint, "resume the image build and watch progress") {
		t.Fatalf("closing hint = %q", hint)
	}
}

func TestFormatResumeState_ReadyImageSkipped(t *testing.T) {
	f := &Formatter{
		diff: &planner.DiffResult{
			State: &types.Project{
				Assets: types.ProjectAssets{
					StateImages: []state.Image{{
						Component: state.Component{ID: "img-3"},
						Status:    state.ImageStatusReady,
					}},
				},
			},
		},
		sty: styles.New(false),
	}
	if got := f.formatResumeState(); got != "" {
		t.Fatalf("expected empty resume state, got:\n%s", got)
	}
}

func TestFormatResumeState_ActiveEndpointSkipped(t *testing.T) {
	f := &Formatter{
		diff: &planner.DiffResult{
			State: &types.Project{
				Endpoints: []types.Endpoint{{
					ID:    "ept-1",
					Plan:  types.EndpointConfig{Name: "api"},
					State: state.Endpoint{Status: state.EndpointStatusActive},
				}},
			},
		},
		sty: styles.New(false),
	}
	if got := f.formatResumeState(); got != "" {
		t.Fatalf("expected empty resume state, got:\n%s", got)
	}
}
