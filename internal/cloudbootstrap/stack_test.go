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

package cloudbootstrap

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/cloudformation"
	cfntypes "github.com/aws/aws-sdk-go-v2/service/cloudformation/types"
	"github.com/aws/smithy-go"
)

type fakeStackAPI struct {
	mu                 sync.Mutex
	stackName          string
	status             cfntypes.StackStatus
	outputs            map[string]string
	parameters         []cfntypes.Parameter
	createCalls        int
	updateCalls        int
	deleteCalls        int
	shouldDeny         bool
	updateReturnsNoOps bool
}

func (f *fakeStackAPI) DescribeStacks(_ context.Context, params *cloudformation.DescribeStacksInput, _ ...func(*cloudformation.Options)) (*cloudformation.DescribeStacksOutput, error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	if f.shouldDeny {
		return nil, &smithy.GenericAPIError{Code: "AccessDenied", Message: "denied"}
	}
	if f.stackName == "" || aws.ToString(params.StackName) != f.stackName {
		return nil, &smithy.GenericAPIError{Code: "ValidationError", Message: "Stack does not exist"}
	}
	return &cloudformation.DescribeStacksOutput{
		Stacks: []cfntypes.Stack{{
			StackName:   aws.String(f.stackName),
			StackId:     aws.String("arn:aws:cloudformation:us-west-2:111:stack/" + f.stackName + "/id"),
			StackStatus: f.status,
			Parameters:  f.parameters,
			Outputs: []cfntypes.Output{
				{OutputKey: aws.String(outputAutomationRoleARN), OutputValue: aws.String(f.outputs[outputAutomationRoleARN])},
				{OutputKey: aws.String(outputSessionRoleARN), OutputValue: aws.String(f.outputs[outputSessionRoleARN])},
				{OutputKey: aws.String(outputSessionInstanceProfileARN), OutputValue: aws.String(f.outputs[outputSessionInstanceProfileARN])},
			},
		}},
	}, nil
}

func (f *fakeStackAPI) CreateStack(_ context.Context, params *cloudformation.CreateStackInput, _ ...func(*cloudformation.Options)) (*cloudformation.CreateStackOutput, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.shouldDeny {
		return nil, &smithy.GenericAPIError{Code: "AccessDenied", Message: "denied"}
	}
	f.createCalls++
	f.stackName = aws.ToString(params.StackName)
	f.status = cfntypes.StackStatusCreateComplete
	f.outputs = map[string]string{
		outputAutomationRoleARN:         "arn:aws:iam::111:role/LvxDeployAutomationRole-prj-test1234",
		outputSessionRoleARN:            "arn:aws:iam::111:role/LvxDeploySessionRole-prj-test1234",
		outputSessionInstanceProfileARN: "arn:aws:iam::111:instance-profile/LvxDeploySessionProfile-prj-test1234",
	}
	return &cloudformation.CreateStackOutput{StackId: aws.String("stack-id")}, nil
}

func (f *fakeStackAPI) UpdateStack(_ context.Context, _ *cloudformation.UpdateStackInput, _ ...func(*cloudformation.Options)) (*cloudformation.UpdateStackOutput, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.shouldDeny {
		return nil, &smithy.GenericAPIError{Code: "AccessDenied", Message: "denied"}
	}
	if f.updateReturnsNoOps {
		return nil, &smithy.GenericAPIError{
			Code:    "ValidationError",
			Message: "No updates are to be performed.",
		}
	}
	f.updateCalls++
	f.status = cfntypes.StackStatusUpdateComplete
	return &cloudformation.UpdateStackOutput{StackId: aws.String("stack-id")}, nil
}

func (f *fakeStackAPI) DeleteStack(_ context.Context, params *cloudformation.DeleteStackInput, _ ...func(*cloudformation.Options)) (*cloudformation.DeleteStackOutput, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.shouldDeny {
		return nil, &smithy.GenericAPIError{Code: "AccessDenied", Message: "denied"}
	}
	f.deleteCalls++
	f.status = cfntypes.StackStatusDeleteComplete
	f.stackName = ""
	return &cloudformation.DeleteStackOutput{}, nil
}

func (f *fakeStackAPI) DescribeStackEvents(context.Context, *cloudformation.DescribeStackEventsInput, ...func(*cloudformation.Options)) (*cloudformation.DescribeStackEventsOutput, error) {
	return &cloudformation.DescribeStackEventsOutput{}, nil
}

func testOperatorRoleARN() string {
	return "arn:aws:iam::111:role/Admin"
}

func testStackDeployRequest() StackDeployRequest {
	return StackDeployRequest{
		ProjectID:        "prj-test1234",
		Region:           "us-west-2",
		OperatorRoleARNs: []string{testOperatorRoleARN()},
	}
}

func TestCFNStackDeployer_CreateOnFirstBootstrap(t *testing.T) {
	t.Parallel()

	fake := &fakeStackAPI{}
	deployer := &CFNStackDeployer{
		NewClient: func(aws.Config) StackAPI { return fake },
		LoadConfig: func(context.Context, string, string) (aws.Config, error) {
			return aws.Config{Region: "us-west-2"}, nil
		},
	}

	outputs, err := deployer.EnsureBootstrapStack(context.Background(), testStackDeployRequest())
	if err != nil {
		t.Fatalf("EnsureBootstrapStack: %v", err)
	}
	if fake.createCalls != 1 {
		t.Fatalf("createCalls = %d, want 1", fake.createCalls)
	}
	if outputs.AutomationRoleARN == "" {
		t.Fatal("expected deploy role ARN")
	}
}

func TestCFNStackDeployer_UpdateOnRepeatBootstrap(t *testing.T) {
	t.Parallel()

	projectID := "prj-test1234"
	fake := &fakeStackAPI{
		stackName: BootstrapStackName(projectID),
		status:    cfntypes.StackStatusCreateComplete,
		outputs: map[string]string{
			outputAutomationRoleARN:         "arn:aws:iam::111:role/LvxDeployAutomationRole-prj-test1234",
			outputSessionRoleARN:            "arn:aws:iam::111:role/LvxDeploySessionRole-prj-test1234",
			outputSessionInstanceProfileARN: "arn:aws:iam::111:instance-profile/LvxDeploySessionProfile-prj-test1234",
		},
		parameters: bootstrapStackParameters(projectID, "us-west-2", []string{testOperatorRoleARN()}),
	}
	// Simulate older template version so an update is required.
	for i := range fake.parameters {
		if aws.ToString(fake.parameters[i].ParameterKey) == "BootstrapTemplateVersion" {
			fake.parameters[i].ParameterValue = aws.String("4")
		}
	}
	deployer := &CFNStackDeployer{
		NewClient: func(aws.Config) StackAPI { return fake },
		LoadConfig: func(context.Context, string, string) (aws.Config, error) {
			return aws.Config{Region: "us-west-2"}, nil
		},
	}

	if _, err := deployer.EnsureBootstrapStack(context.Background(), testStackDeployRequest()); err != nil {
		t.Fatalf("EnsureBootstrapStack: %v", err)
	}
	if fake.updateCalls != 1 {
		t.Fatalf("updateCalls = %d, want 1", fake.updateCalls)
	}
	if fake.createCalls != 0 {
		t.Fatalf("createCalls = %d, want 0", fake.createCalls)
	}
}

func TestCFNStackDeployer_InsufficientPrivileges(t *testing.T) {
	t.Parallel()

	fake := &fakeStackAPI{shouldDeny: true}
	deployer := &CFNStackDeployer{
		NewClient: func(aws.Config) StackAPI { return fake },
		LoadConfig: func(context.Context, string, string) (aws.Config, error) {
			return aws.Config{Region: "us-west-2"}, nil
		},
	}

	_, err := deployer.EnsureBootstrapStack(context.Background(), testStackDeployRequest())
	if !errors.Is(err, ErrBootstrapPrivileges) {
		t.Fatalf("expected ErrBootstrapPrivileges, got %v", err)
	}
}

func TestCFNStackDeployer_AttemptsUpdateWhenParametersMatch(t *testing.T) {
	t.Parallel()

	projectID := "prj-test1234"
	fake := &fakeStackAPI{
		stackName: BootstrapStackName(projectID),
		status:    cfntypes.StackStatusCreateComplete,
		outputs: map[string]string{
			outputAutomationRoleARN:         "arn:aws:iam::111:role/LvxDeployAutomationRole-prj-test1234",
			outputSessionRoleARN:            "arn:aws:iam::111:role/LvxDeploySessionRole-prj-test1234",
			outputSessionInstanceProfileARN: "arn:aws:iam::111:instance-profile/LvxDeploySessionProfile-prj-test1234",
		},
		parameters: bootstrapStackParameters(projectID, "us-west-2", []string{testOperatorRoleARN()}),
	}
	deployer := &CFNStackDeployer{
		NewClient: func(aws.Config) StackAPI { return fake },
		LoadConfig: func(context.Context, string, string) (aws.Config, error) {
			return aws.Config{Region: "us-west-2"}, nil
		},
	}

	if _, err := deployer.EnsureBootstrapStack(context.Background(), testStackDeployRequest()); err != nil {
		t.Fatalf("EnsureBootstrapStack: %v", err)
	}
	if fake.updateCalls != 1 {
		t.Fatalf("updateCalls = %d, want 1", fake.updateCalls)
	}
	if fake.createCalls != 0 {
		t.Fatalf("createCalls = %d, want 0", fake.createCalls)
	}
}

func TestCFNStackDeployer_NoUpdatesIsSuccess(t *testing.T) {
	t.Parallel()

	projectID := "prj-test1234"
	fake := &fakeStackAPI{
		stackName:          BootstrapStackName(projectID),
		status:             cfntypes.StackStatusCreateComplete,
		updateReturnsNoOps: true,
		outputs: map[string]string{
			outputAutomationRoleARN:         "arn:aws:iam::111:role/LvxDeployAutomationRole-prj-test1234",
			outputSessionRoleARN:            "arn:aws:iam::111:role/LvxDeploySessionRole-prj-test1234",
			outputSessionInstanceProfileARN: "arn:aws:iam::111:instance-profile/LvxDeploySessionProfile-prj-test1234",
		},
		parameters: bootstrapStackParameters(projectID, "us-west-2", []string{testOperatorRoleARN()}),
	}
	for i := range fake.parameters {
		if aws.ToString(fake.parameters[i].ParameterKey) == "BootstrapTemplateVersion" {
			fake.parameters[i].ParameterValue = aws.String("4")
		}
	}
	deployer := &CFNStackDeployer{
		NewClient: func(aws.Config) StackAPI { return fake },
		LoadConfig: func(context.Context, string, string) (aws.Config, error) {
			return aws.Config{Region: "us-west-2"}, nil
		},
	}

	if _, err := deployer.EnsureBootstrapStack(context.Background(), testStackDeployRequest()); err != nil {
		t.Fatalf("expected no-update success, got %v", err)
	}
}

func testStackOutputs(projectID string) StackOutputs {
	return StackOutputs{
		StackName:                 BootstrapStackName(projectID),
		StackID:                   fmt.Sprintf("arn:aws:cloudformation:us-west-2:111122223333:stack/%s/id", BootstrapStackName(projectID)),
		AutomationRoleARN:         fmt.Sprintf("arn:aws:iam::111122223333:role/LvxDeployAutomationRole-%s", projectID),
		SessionRoleARN:            fmt.Sprintf("arn:aws:iam::111122223333:role/LvxDeploySessionRole-%s", projectID),
		SessionInstanceProfileARN: fmt.Sprintf("arn:aws:iam::111122223333:instance-profile/LvxDeploySessionProfile-%s", projectID),
	}
}

func testAssumeVerifier(projectID string) AssumeAutomationRoleVerifier {
	return func(_ context.Context, _, _, automationRoleARN string) (AWSIdentity, error) {
		return AWSIdentity{
			AccountID: "111122223333",
			CallerARN: fmt.Sprintf("arn:aws:sts::111122223333:assumed-role/LvxDeployAutomationRole-%s/lvx-bootstrap-verify", projectID),
		}, nil
	}
}

func testStackDeployer(outputs StackOutputs) StackDeployer {
	return stackDeployerFunc(func(context.Context, StackDeployRequest) (StackOutputs, error) {
		return outputs, nil
	})
}

type stackDeployerFunc func(context.Context, StackDeployRequest) (StackOutputs, error)

func (f stackDeployerFunc) EnsureBootstrapStack(ctx context.Context, req StackDeployRequest) (StackOutputs, error) {
	return f(ctx, req)
}
