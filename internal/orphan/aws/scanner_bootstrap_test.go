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
	"testing"

	"lvx-deploy/internal/orphan"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/cloudformation"
	cfntypes "github.com/aws/aws-sdk-go-v2/service/cloudformation/types"
)

type fakeCFNScanner struct {
	stackName string
}

func (f *fakeCFNScanner) DescribeStacks(_ context.Context, params *cloudformation.DescribeStacksInput, _ ...func(*cloudformation.Options)) (*cloudformation.DescribeStacksOutput, error) {
	if aws.ToString(params.StackName) != f.stackName {
		return &cloudformation.DescribeStacksOutput{}, nil
	}
	return &cloudformation.DescribeStacksOutput{
		Stacks: []cfntypes.Stack{{
			StackName: aws.String(f.stackName),
			StackId:   aws.String("arn:aws:cloudformation:us-west-2:111:stack/" + f.stackName + "/id"),
		}},
	}, nil
}

func TestScanBootstrapStack_RemainingAfterTeardown(t *testing.T) {
	stackName := "lvx-prj-test1234-bootstrap"
	scanner, err := NewScannerWithAll(
		"prj-test1234", "us-west-2", false, NetworkResources{}, ProjectResources{
			BootstrapStackName: stackName,
		}, ClaimSets{}, &fakeNetworkEC2Scanner{}, nil, nil, nil, nil, nil,
	)
	if err != nil {
		t.Fatal(err)
	}
	scanner = scanner.WithCFN(&fakeCFNScanner{stackName: stackName})

	records, count, err := scanner.scanBootstrapStack(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if count != 1 || len(records) != 1 {
		t.Fatalf("records = %#v count = %d", records, count)
	}
	if records[0].Reason != orphan.ReasonBootstrapStackRemaining {
		t.Fatalf("reason = %q", records[0].Reason)
	}
}

func TestScanBootstrapStack_SkipsWhenProjectCloudActive(t *testing.T) {
	stackName := "lvx-prj-test1234-bootstrap"
	scanner, err := NewScannerWithAll(
		"prj-test1234", "us-west-2", false, NetworkResources{}, ProjectResources{
			BootstrapStackName: stackName,
			ProjectCloudActive: true,
		}, ClaimSets{}, &fakeNetworkEC2Scanner{}, nil, nil, nil, nil, nil,
	)
	if err != nil {
		t.Fatal(err)
	}
	scanner = scanner.WithCFN(&fakeCFNScanner{stackName: stackName})

	records, count, err := scanner.scanBootstrapStack(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if count != 0 || len(records) != 0 {
		t.Fatalf("records = %#v count = %d", records, count)
	}
}
