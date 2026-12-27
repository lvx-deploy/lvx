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
	"strings"
	"time"

	"lvx-deploy/internal/cloudbootstrap/template"
	"lvx-deploy/internal/defaults"
	"lvx-deploy/internal/deploy/providers/aws/pullthrough"
	awstags "lvx-deploy/internal/deploy/providers/aws/tags"
	"lvx-deploy/internal/runtimecache"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/cloudformation"
	cfntypes "github.com/aws/aws-sdk-go-v2/service/cloudformation/types"
	"github.com/aws/aws-sdk-go-v2/service/ecr"
	"github.com/aws/smithy-go"
)

// StackDeployRequest configures bootstrap stack create/update.
type StackDeployRequest struct {
	ProjectID        string
	AccountID        string
	Region           string
	Profile          string
	OperatorRoleARNs []string
	Progress         ProgressReporter
}

// StackDeployer creates or updates the bootstrap CloudFormation stack.
type StackDeployer interface {
	EnsureBootstrapStack(ctx context.Context, req StackDeployRequest) (StackOutputs, error)
}

// CFNStackDeployer deploys the bootstrap IAM stack using CloudFormation.
type CFNStackDeployer struct {
	NewClient         func(cfg aws.Config) StackAPI
	NewTemplateReader func(cfg aws.Config) pullthrough.TemplateReader
	LoadConfig        func(ctx context.Context, profile, region string) (aws.Config, error)
}

// StackAPI is the CloudFormation surface used by bootstrap.
type StackAPI interface {
	DescribeStacks(ctx context.Context, params *cloudformation.DescribeStacksInput, optFns ...func(*cloudformation.Options)) (*cloudformation.DescribeStacksOutput, error)
	CreateStack(ctx context.Context, params *cloudformation.CreateStackInput, optFns ...func(*cloudformation.Options)) (*cloudformation.CreateStackOutput, error)
	UpdateStack(ctx context.Context, params *cloudformation.UpdateStackInput, optFns ...func(*cloudformation.Options)) (*cloudformation.UpdateStackOutput, error)
	DeleteStack(ctx context.Context, params *cloudformation.DeleteStackInput, optFns ...func(*cloudformation.Options)) (*cloudformation.DeleteStackOutput, error)
	DescribeStackEvents(ctx context.Context, params *cloudformation.DescribeStackEventsInput, optFns ...func(*cloudformation.Options)) (*cloudformation.DescribeStackEventsOutput, error)
}

type cfnClient struct {
	inner *cloudformation.Client
}

func (c cfnClient) DescribeStacks(ctx context.Context, params *cloudformation.DescribeStacksInput, optFns ...func(*cloudformation.Options)) (*cloudformation.DescribeStacksOutput, error) {
	return c.inner.DescribeStacks(ctx, params, optFns...)
}

func (c cfnClient) CreateStack(ctx context.Context, params *cloudformation.CreateStackInput, optFns ...func(*cloudformation.Options)) (*cloudformation.CreateStackOutput, error) {
	return c.inner.CreateStack(ctx, params, optFns...)
}

func (c cfnClient) UpdateStack(ctx context.Context, params *cloudformation.UpdateStackInput, optFns ...func(*cloudformation.Options)) (*cloudformation.UpdateStackOutput, error) {
	return c.inner.UpdateStack(ctx, params, optFns...)
}

func (c cfnClient) DeleteStack(ctx context.Context, params *cloudformation.DeleteStackInput, optFns ...func(*cloudformation.Options)) (*cloudformation.DeleteStackOutput, error) {
	return c.inner.DeleteStack(ctx, params, optFns...)
}

func (c cfnClient) DescribeStackEvents(ctx context.Context, params *cloudformation.DescribeStackEventsInput, optFns ...func(*cloudformation.Options)) (*cloudformation.DescribeStackEventsOutput, error) {
	return c.inner.DescribeStackEvents(ctx, params, optFns...)
}

// NewCFNStackDeployer returns a deployer with default AWS config loading.
func NewCFNStackDeployer() *CFNStackDeployer {
	return &CFNStackDeployer{
		NewClient: func(cfg aws.Config) StackAPI {
			return cfnClient{inner: cloudformation.NewFromConfig(cfg)}
		},
		LoadConfig:        loadAWSConfig,
		NewTemplateReader: func(cfg aws.Config) pullthrough.TemplateReader { return ecr.NewFromConfig(cfg) },
	}
}

// EnsureBootstrapStack creates or updates the bootstrap stack and waits for completion.
func (d *CFNStackDeployer) EnsureBootstrapStack(ctx context.Context, req StackDeployRequest) (StackOutputs, error) {
	if d == nil || d.NewClient == nil || d.LoadConfig == nil {
		return StackOutputs{}, fmt.Errorf("bootstrap stack deployer is not configured")
	}

	projectID := strings.TrimSpace(req.ProjectID)
	region := strings.TrimSpace(req.Region)
	operatorRoleARNs := NormalizeOperatorRoleARNs(req.OperatorRoleARNs)
	if projectID == "" || region == "" || len(operatorRoleARNs) == 0 {
		return StackOutputs{}, fmt.Errorf("project ID, region, and at least one operator role ARN are required")
	}

	cfg, err := d.LoadConfig(ctx, strings.TrimSpace(req.Profile), region)
	if err != nil {
		return StackOutputs{}, fmt.Errorf("failed to load AWS configuration: %w", err)
	}

	client := d.NewClient(cfg)
	stackName := BootstrapStackName(projectID)
	params := bootstrapStackParameters(projectID, region, operatorRoleARNs)

	progress := progressReporterOrNoop(req.Progress)
	progress.StepRunning("Check bootstrap CloudFormation stack")
	existing, err := client.DescribeStacks(ctx, &cloudformation.DescribeStacksInput{
		StackName: aws.String(stackName),
	})
	if err != nil && !isCFNStackNotFound(err) {
		if isAccessDenied(err) {
			return StackOutputs{}, fmt.Errorf("%w: %v", ErrBootstrapPrivileges, err)
		}
		return StackOutputs{}, fmt.Errorf("describe bootstrap stack: %w", err)
	}
	progress.StepSuccess("Check bootstrap CloudFormation stack")

	// The existing bootstrap operator provisions the template through CloudFormation.
	// The deploy role needs only project-scoped writes on individual repositories.
	if d.NewTemplateReader != nil {
		prefix := defaults.RuntimePullThroughCacheRulePrefix(projectID)
		current, err := pullthrough.InspectTemplate(ctx, d.NewTemplateReader(cfg), req.AccountID, prefix, projectID)
		if err != nil {
			return StackOutputs{}, fmt.Errorf("check bootstrap ECR template: %w", err)
		}
		if current != nil && (existing == nil || len(existing.Stacks) == 0 || stackParameterMap(existing.Stacks[0].Parameters)["RuntimeCacheLifecyclePolicy"] == "") {
			return StackOutputs{}, fmt.Errorf("ECR repository creation template %q already exists outside this bootstrap stack; review its ownership in AWS", prefix)
		}
		if current == nil && existing != nil && len(existing.Stacks) > 0 && stackParameterMap(existing.Stacks[0].Parameters)["RuntimeCacheLifecyclePolicy"] != "" {
			return StackOutputs{}, fmt.Errorf("ECR repository creation template %q is missing from the bootstrap stack; repair the stack's ECR resource in AWS", prefix)
		}
	}

	stackAction := "reuse"
	if err != nil {
		stackAction = "create"
		progress.StepRunning("Create bootstrap IAM stack")
		_, err = client.CreateStack(ctx, &cloudformation.CreateStackInput{
			StackName:    aws.String(stackName),
			TemplateBody: aws.String(template.IAMStackYAML),
			Parameters:   params,
			Capabilities: []cfntypes.Capability{cfntypes.CapabilityCapabilityNamedIam},
			Tags:         bootstrapStackTags(projectID),
		})
		if err != nil {
			if isAccessDenied(err) {
				return StackOutputs{}, fmt.Errorf("%w: %v", ErrBootstrapPrivileges, err)
			}
			return StackOutputs{}, fmt.Errorf("create bootstrap stack: %w", err)
		}
		progress.StepSuccess("Create bootstrap IAM stack")
	} else if len(existing.Stacks) > 0 {
		stackAction = "update"
		progress.StepRunning("Update bootstrap IAM stack")
		_, err = client.UpdateStack(ctx, &cloudformation.UpdateStackInput{
			StackName:    aws.String(stackName),
			TemplateBody: aws.String(template.IAMStackYAML),
			Parameters:   params,
			Capabilities: []cfntypes.Capability{cfntypes.CapabilityCapabilityNamedIam},
		})
		if err != nil {
			if isNoUpdates(err) {
				stackAction = "current"
				progress.StepDetail("Bootstrap IAM stack is already current")
			} else if isAccessDenied(err) {
				return StackOutputs{}, fmt.Errorf("%w: %v", ErrBootstrapPrivileges, err)
			} else {
				return StackOutputs{}, fmt.Errorf("update bootstrap stack: %w", err)
			}
		}
		progress.StepSuccess("Update bootstrap IAM stack")
	}

	if stackAction == "current" {
		out, err := client.DescribeStacks(ctx, &cloudformation.DescribeStacksInput{
			StackName: aws.String(stackName),
		})
		if err != nil {
			return StackOutputs{}, fmt.Errorf("describe bootstrap stack: %w", err)
		}
		if len(out.Stacks) == 0 {
			return StackOutputs{}, fmt.Errorf("bootstrap stack %q missing after no-op update", stackName)
		}
		return parseStackOutputsFromStack(out.Stacks[0], stackName)
	}

	waitLabel := "Wait for bootstrap CloudFormation stack"
	switch stackAction {
	case "create":
		waitLabel = "Wait for bootstrap IAM stack creation"
	case "update":
		waitLabel = "Wait for bootstrap IAM stack update"
	}
	progress.StepRunning(waitLabel)
	final, err := waitForStack(ctx, client, stackName, progress)
	if err != nil {
		return StackOutputs{}, err
	}
	progress.StepSuccess(waitLabel)

	outputMap := map[string]string{}
	for _, out := range final.Outputs {
		outputMap[aws.ToString(out.OutputKey)] = aws.ToString(out.OutputValue)
	}
	parsed, err := ParseStackOutputs(stackName, aws.ToString(final.StackId), outputMap)
	if err != nil {
		return StackOutputs{}, err
	}
	return parsed, nil
}

func bootstrapStackParameters(projectID, region string, operatorRoleARNs []string) []cfntypes.Parameter {
	return []cfntypes.Parameter{
		{ParameterKey: aws.String("ProjectID"), ParameterValue: aws.String(projectID)},
		{ParameterKey: aws.String("OperatorRoleArns"), ParameterValue: aws.String(FormatOperatorRoleARNsParam(operatorRoleARNs))},
		{ParameterKey: aws.String("AWSRegion"), ParameterValue: aws.String(region)},
		{ParameterKey: aws.String("BootstrapTemplateVersion"), ParameterValue: aws.String(BootstrapTemplateVersion)},
		{ParameterKey: aws.String("RuntimeCacheLifecyclePolicy"), ParameterValue: aws.String(runtimecache.LifecyclePolicy())},
	}
}

func bootstrapStackMatchesDesired(stack cfntypes.Stack, desired []cfntypes.Parameter) bool {
	current := stackParameterMap(stack.Parameters)
	want := stackParameterMap(desired)
	for _, key := range []string{"ProjectID", "AWSRegion", "BootstrapTemplateVersion"} {
		if strings.TrimSpace(current[key]) != strings.TrimSpace(want[key]) {
			return false
		}
	}
	currentRoles := ParseOperatorRoleARNsParam(current["OperatorRoleArns"])
	wantRoles := ParseOperatorRoleARNsParam(want["OperatorRoleArns"])
	return OperatorRoleARNsEqual(currentRoles, wantRoles)
}

func stackParameterMap(params []cfntypes.Parameter) map[string]string {
	out := make(map[string]string, len(params))
	for _, param := range params {
		out[aws.ToString(param.ParameterKey)] = aws.ToString(param.ParameterValue)
	}
	return out
}

func parseStackOutputsFromStack(stack cfntypes.Stack, stackName string) (StackOutputs, error) {
	outputMap := map[string]string{}
	for _, out := range stack.Outputs {
		outputMap[aws.ToString(out.OutputKey)] = aws.ToString(out.OutputValue)
	}
	return ParseStackOutputs(stackName, aws.ToString(stack.StackId), outputMap)
}

func waitForStack(ctx context.Context, client StackAPI, stackName string, progress ProgressReporter) (*cfntypes.Stack, error) {
	const pollInterval = 5 * time.Second
	deadline := time.Now().Add(15 * time.Minute)

	for {
		out, err := client.DescribeStacks(ctx, &cloudformation.DescribeStacksInput{
			StackName: aws.String(stackName),
		})
		if err != nil {
			return nil, fmt.Errorf("wait for bootstrap stack: %w", err)
		}
		if len(out.Stacks) == 0 {
			return nil, fmt.Errorf("bootstrap stack %q disappeared while waiting", stackName)
		}
		stack := out.Stacks[0]
		switch stack.StackStatus {
		case cfntypes.StackStatusCreateComplete, cfntypes.StackStatusUpdateComplete:
			return &stack, nil
		case cfntypes.StackStatusCreateFailed, cfntypes.StackStatusRollbackComplete,
			cfntypes.StackStatusRollbackFailed, cfntypes.StackStatusUpdateRollbackComplete,
			cfntypes.StackStatusUpdateRollbackFailed, cfntypes.StackStatusDeleteComplete,
			cfntypes.StackStatusDeleteFailed:
			reason := latestStackFailure(ctx, client, stackName)
			if reason != "" {
				return nil, fmt.Errorf("bootstrap stack failed: %s (%s)", stack.StackStatus, reason)
			}
			return nil, fmt.Errorf("bootstrap stack failed: %s", stack.StackStatus)
		}

		if time.Now().After(deadline) {
			return nil, fmt.Errorf("timed out waiting for bootstrap stack %q", stackName)
		}

		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(pollInterval):
		}
	}
}

func latestStackFailure(ctx context.Context, client StackAPI, stackName string) string {
	out, err := client.DescribeStackEvents(ctx, &cloudformation.DescribeStackEventsInput{
		StackName: aws.String(stackName),
	})
	if err != nil || len(out.StackEvents) == 0 {
		return ""
	}
	for _, event := range out.StackEvents {
		status := event.ResourceStatus
		if strings.Contains(string(status), "FAILED") {
			reason := aws.ToString(event.ResourceStatusReason)
			if reason != "" {
				return reason
			}
		}
	}
	return ""
}

// IsCFNStackNotFound reports whether err indicates the CloudFormation stack does not exist.
func IsCFNStackNotFound(err error) bool {
	return isCFNStackNotFound(err)
}

func isCFNStackNotFound(err error) bool {
	var apiErr smithy.APIError
	if errors.As(err, &apiErr) {
		return apiErr.ErrorCode() == "ValidationError" &&
			strings.Contains(strings.ToLower(apiErr.ErrorMessage()), "does not exist")
	}
	return false
}

func isNoUpdates(err error) bool {
	var apiErr smithy.APIError
	if errors.As(err, &apiErr) {
		return apiErr.ErrorCode() == "ValidationError" &&
			strings.Contains(strings.ToLower(apiErr.ErrorMessage()), "no updates are to be performed")
	}
	return false
}

func isAccessDenied(err error) bool {
	var apiErr smithy.APIError
	if errors.As(err, &apiErr) {
		switch apiErr.ErrorCode() {
		case "AccessDenied", "AccessDeniedException", "UnauthorizedOperation":
			return true
		}
	}
	return strings.Contains(strings.ToLower(err.Error()), "accessdenied")
}

func bootstrapStackTags(projectID string) []cfntypes.Tag {
	tagMap := awstags.BuildLvxTagMap(awstags.Context{
		ProjectID: projectID,
		Component: "project",
		Resource:  "bootstrap_stack",
	})
	tags := make([]cfntypes.Tag, 0, len(tagMap))
	for key, value := range tagMap {
		tags = append(tags, cfntypes.Tag{Key: aws.String(key), Value: aws.String(value)})
	}
	return tags
}

func loadAWSConfig(ctx context.Context, profile, region string) (aws.Config, error) {
	return loadBootstrapAWSConfig(ctx, profile, region)
}
