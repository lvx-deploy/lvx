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

package aws

import (
	"context"
	"fmt"
	"strings"

	"lvx-deploy/internal/cloudbootstrap"
	"lvx-deploy/internal/orphan"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/cloudformation"
)

const deletionOrderBootstrapStack = 21

// CFNScannerAPI captures CloudFormation read operations for orphan scans.
type CFNScannerAPI interface {
	DescribeStacks(ctx context.Context, params *cloudformation.DescribeStacksInput, optFns ...func(*cloudformation.Options)) (*cloudformation.DescribeStacksOutput, error)
}

// WithCFN attaches a CloudFormation client for bootstrap stack scans.
func (s *Scanner) WithCFN(client CFNScannerAPI) *Scanner {
	if s != nil {
		s.cfn = client
	}
	return s
}

func (s *Scanner) scanBootstrapStack(ctx context.Context) ([]orphan.Record, int, error) {
	if s == nil || s.cfn == nil || s.project.ProjectCloudActive {
		return nil, 0, nil
	}

	stackName := strings.TrimSpace(s.project.BootstrapStackName)
	if stackName == "" {
		stackName = cloudbootstrap.BootstrapStackName(s.projectID)
	}

	out, err := s.cfn.DescribeStacks(ctx, &cloudformation.DescribeStacksInput{
		StackName: aws.String(stackName),
	})
	if isCFNStackNotFound(err) {
		return nil, 0, nil
	}
	if err != nil {
		return nil, 0, fmt.Errorf("failed to describe bootstrap stack %s: %w", stackName, err)
	}
	if len(out.Stacks) == 0 {
		return nil, 0, nil
	}

	stack := out.Stacks[0]
	record := orphan.Record{
		Provider:      "aws",
		Region:        s.region,
		Service:       "cloudformation",
		ResourceType:  "bootstrap_stack",
		ResourceID:    stackName,
		Name:          stackName,
		ComponentID:   "project",
		Reason:        orphan.ReasonBootstrapStackRemaining,
		DeletionOrder: deletionOrderBootstrapStack,
	}
	if stack.StackId != nil {
		record.ResourceID = aws.ToString(stack.StackId)
	}
	return []orphan.Record{record}, 1, nil
}

func isCFNStackNotFound(err error) bool {
	return cloudbootstrap.IsCFNStackNotFound(err)
}
