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

package purge

import (
	"context"
	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/ec2"
	ec2types "github.com/aws/aws-sdk-go-v2/service/ec2/types"
	"github.com/aws/smithy-go"
	"testing"
)

type tagFake struct{}

func (tagFake) DescribeSnapshots(context.Context, *ec2.DescribeSnapshotsInput, ...func(*ec2.Options)) (*ec2.DescribeSnapshotsOutput, error) {
	panic("unexpected snapshot lookup")
}

type staleSnapshotTags struct{ tagFake }

func (staleSnapshotTags) DescribeSnapshots(context.Context, *ec2.DescribeSnapshotsInput, ...func(*ec2.Options)) (*ec2.DescribeSnapshotsOutput, error) {
	return nil, &smithy.GenericAPIError{Code: "InvalidSnapshot.NotFound", Message: "deleted"}
}

func (staleSnapshotTags) DescribeTags(_ context.Context, in *ec2.DescribeTagsInput, _ ...func(*ec2.Options)) (*ec2.DescribeTagsOutput, error) {
	id := "snap-stale"
	if aws.ToString(in.Filters[0].Name) == "key" {
		return &ec2.DescribeTagsOutput{Tags: []ec2types.TagDescription{{ResourceId: aws.String(id), Key: aws.String(in.Filters[0].Values[0]), Value: aws.String("prj-test1234")}}}, nil
	}
	return &ec2.DescribeTagsOutput{Tags: []ec2types.TagDescription{{ResourceId: aws.String(id), Key: aws.String("lvx-deploy:project_id"), Value: aws.String("prj-test1234")}, {ResourceId: aws.String(id), Key: aws.String("lvx-deploy:managed"), Value: aws.String("true")}}}, nil
}

func TestEC2TagCandidatesIgnoresDeletedSnapshotWithStaleTags(t *testing.T) {
	got, err := ec2TagCandidates(context.Background(), "prj-test1234", staleSnapshotTags{})
	if err != nil || len(got) != 0 {
		t.Fatalf("stale snapshot should be omitted: %v, %v", got, err)
	}
}

func (tagFake) DescribeInstances(context.Context, *ec2.DescribeInstancesInput, ...func(*ec2.Options)) (*ec2.DescribeInstancesOutput, error) {
	panic("unexpected instance lookup")
}

func (tagFake) DescribeNatGateways(context.Context, *ec2.DescribeNatGatewaysInput, ...func(*ec2.Options)) (*ec2.DescribeNatGatewaysOutput, error) {
	panic("unexpected NAT gateway lookup")
}

func (tagFake) DescribeTags(_ context.Context, in *ec2.DescribeTagsInput, _ ...func(*ec2.Options)) (*ec2.DescribeTagsOutput, error) {
	if aws.ToString(in.Filters[0].Name) == "key" {
		key := in.Filters[0].Values[0]

		if in.NextToken == nil {
			return &ec2.DescribeTagsOutput{NextToken: aws.String("next"), Tags: []ec2types.TagDescription{{ResourceId: aws.String("vpc-good"), Key: aws.String(key), Value: aws.String("prj-test1234")}}}, nil
		}
		return &ec2.DescribeTagsOutput{Tags: []ec2types.TagDescription{{ResourceId: aws.String("vol-unknown"), Key: aws.String(key), Value: aws.String("prj-test1234")}}}, nil
	}
	id := in.Filters[0].Values[0]
	prefix := "lvx-deploy:"
	return &ec2.DescribeTagsOutput{Tags: []ec2types.TagDescription{{ResourceId: aws.String(id), Key: aws.String(prefix + "project_id"), Value: aws.String("prj-test1234")}, {ResourceId: aws.String(id), Key: aws.String(prefix + "managed"), Value: aws.String("true")}}}, nil
}
func TestEC2TagCandidatesPaginatesAndPreservesUnknown(t *testing.T) {
	got, err := ec2TagCandidates(context.Background(), "prj-test1234", tagFake{})
	if err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"vpc\tvpc-good", "volume\tvol-unknown"} {
		if _, ok := got[key]; !ok {
			t.Errorf("missing %s", key)
		}
	}
	if len(got) != 2 {
		t.Fatalf("unexpected %v", got)
	}
}
