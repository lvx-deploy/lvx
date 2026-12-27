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
	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/cloudformation"
	cfntypes "github.com/aws/aws-sdk-go-v2/service/cloudformation/types"
	purgecore "lvx-deploy/internal/purge"
	"testing"
)

type stackFake struct {
	unknown bool
	deleted bool
	arn     string
}

func (f *stackFake) DescribeStacks(context.Context, *cloudformation.DescribeStacksInput, ...func(*cloudformation.Options)) (*cloudformation.DescribeStacksOutput, error) {
	return &cloudformation.DescribeStacksOutput{Stacks: []cfntypes.Stack{{StackId: aws.String(f.arn), StackName: aws.String("lvx-prj-test1234-bootstrap"), Tags: []cfntypes.Tag{{Key: aws.String("lvx-deploy:managed"), Value: aws.String("true")}, {Key: aws.String("lvx-deploy:project_id"), Value: aws.String("prj-test1234")}}}}}, nil
}
func (f *stackFake) ListStackResources(_ context.Context, in *cloudformation.ListStackResourcesInput, _ ...func(*cloudformation.Options)) (*cloudformation.ListStackResourcesOutput, error) {
	if in.NextToken == nil {
		return &cloudformation.ListStackResourcesOutput{NextToken: aws.String("next"), StackResourceSummaries: []cfntypes.StackResourceSummary{{LogicalResourceId: aws.String("LvxDeployAutomationRole"), ResourceType: aws.String("AWS::IAM::Role"), PhysicalResourceId: aws.String("LvxDeployAutomationRole-prj-test1234")}}}, nil
	}
	if f.unknown {
		return &cloudformation.ListStackResourcesOutput{StackResourceSummaries: []cfntypes.StackResourceSummary{{LogicalResourceId: aws.String("UserBucket"), ResourceType: aws.String("AWS::S3::Bucket"), PhysicalResourceId: aws.String("bucket")}}}, nil
	}
	return &cloudformation.ListStackResourcesOutput{}, nil
}
func (f *stackFake) DeleteStack(context.Context, *cloudformation.DeleteStackInput, ...func(*cloudformation.Options)) (*cloudformation.DeleteStackOutput, error) {
	f.deleted = true
	return &cloudformation.DeleteStackOutput{}, nil
}
func TestDeleteBootstrapStackRejectsUnknownResources(t *testing.T) {
	scope := purgecore.Scope{AccountID: "123456789012", Region: "us-west-2", ProjectID: "prj-test1234"}
	name := "arn:aws:cloudformation:us-west-2:123456789012:stack/lvx-prj-test1234-bootstrap/id"
	f := &stackFake{arn: name, unknown: true}
	if _, err := DeleteBootstrapStack(context.Background(), f, scope, name); err == nil || f.deleted {
		t.Fatal("expected refusal for unexpected resource")
	}
	f.unknown = false
	pending, err := DeleteBootstrapStack(context.Background(), f, scope, name)
	if err != nil || !pending || !f.deleted {
		t.Fatalf("expected pending deletion: %v", err)
	}
}
