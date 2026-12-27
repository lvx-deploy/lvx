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
	"fmt"
	"strings"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/cloudformation"
	cfntypes "github.com/aws/aws-sdk-go-v2/service/cloudformation/types"
)

// StackDeleteRequest configures bootstrap stack deletion.
type StackDeleteRequest struct {
	StackName string
	Region    string
	Profile   string
	Progress  ProgressReporter
	Timeout   time.Duration
}

// StackDeleter deletes the bootstrap CloudFormation stack using operator credentials.
type StackDeleter interface {
	DeleteBootstrapStack(ctx context.Context, req StackDeleteRequest) error
}

// CFNStackDeleter deletes the bootstrap IAM stack using CloudFormation.
type CFNStackDeleter struct {
	NewClient  func(cfg aws.Config) StackAPI
	LoadConfig func(ctx context.Context, profile, region string) (aws.Config, error)
}

// NewCFNStackDeleter returns a deleter with default AWS config loading.
func NewCFNStackDeleter() *CFNStackDeleter {
	return &CFNStackDeleter{
		NewClient: func(cfg aws.Config) StackAPI {
			return cfnClient{inner: cloudformation.NewFromConfig(cfg)}
		},
		LoadConfig: loadAWSConfig,
	}
}

// DeleteBootstrapStack deletes the bootstrap stack and waits for completion.
func (d *CFNStackDeleter) DeleteBootstrapStack(ctx context.Context, req StackDeleteRequest) error {
	if d == nil || d.NewClient == nil || d.LoadConfig == nil {
		return fmt.Errorf("bootstrap stack deleter is not configured")
	}

	stackName := strings.TrimSpace(req.StackName)
	if stackName == "" {
		return nil
	}

	region := strings.TrimSpace(req.Region)
	if region == "" {
		return fmt.Errorf("region is required to delete bootstrap stack")
	}

	progress := progressReporterOrNoop(req.Progress)

	cfg, err := d.LoadConfig(ctx, strings.TrimSpace(req.Profile), region)
	if err != nil {
		return err
	}

	client := d.NewClient(cfg)

	progress.StepRunning("Check bootstrap CloudFormation stack")
	_, err = client.DescribeStacks(ctx, &cloudformation.DescribeStacksInput{
		StackName: aws.String(stackName),
	})
	if isCFNStackNotFound(err) {
		progress.StepSuccess("Check bootstrap CloudFormation stack")
		return nil
	}
	if err != nil {
		if isAccessDenied(err) {
			return fmt.Errorf("%w: %v", ErrBootstrapDeletePrivileges, err)
		}
		return fmt.Errorf("describe bootstrap stack: %w", err)
	}
	progress.StepSuccess("Check bootstrap CloudFormation stack")

	progress.StepRunning("Delete bootstrap IAM stack")
	_, err = client.DeleteStack(ctx, &cloudformation.DeleteStackInput{
		StackName: aws.String(stackName),
	})
	if err != nil {
		if isAccessDenied(err) {
			return fmt.Errorf("%w: %v", ErrBootstrapDeletePrivileges, err)
		}
		return fmt.Errorf("delete bootstrap stack: %w", err)
	}
	progress.StepSuccess("Delete bootstrap IAM stack")

	timeout := req.Timeout
	if timeout <= 0 {
		timeout = 15 * time.Minute
	}
	progress.StepRunning("Wait for bootstrap stack deletion")
	if err := waitForStackDelete(ctx, client, stackName, timeout, progress); err != nil {
		return err
	}
	progress.StepSuccess("Wait for bootstrap stack deletion")
	return nil
}

func waitForStackDelete(ctx context.Context, client StackAPI, stackName string, timeout time.Duration, progress ProgressReporter) error {
	const pollInterval = 5 * time.Second
	deadline := time.Now().Add(timeout)

	for {
		out, err := client.DescribeStacks(ctx, &cloudformation.DescribeStacksInput{
			StackName: aws.String(stackName),
		})
		if isCFNStackNotFound(err) || (err == nil && len(out.Stacks) == 0) {
			return nil
		}
		if err != nil {
			return fmt.Errorf("wait for bootstrap stack deletion: %w", err)
		}

		stack := out.Stacks[0]
		switch stack.StackStatus {
		case cfntypes.StackStatusDeleteComplete:
			return nil
		case cfntypes.StackStatusDeleteFailed:
			reason := latestStackFailure(ctx, client, stackName)
			if reason != "" {
				return fmt.Errorf("bootstrap stack deletion failed: %s (%s)", stack.StackStatus, reason)
			}
			return fmt.Errorf("bootstrap stack deletion failed: %s", stack.StackStatus)
		}

		if time.Now().After(deadline) {
			return fmt.Errorf("timed out waiting for bootstrap stack %q deletion", stackName)
		}

		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(pollInterval):
		}
	}
}
