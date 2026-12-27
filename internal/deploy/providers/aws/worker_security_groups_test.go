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
	"testing/synctest"
	"time"

	awstags "lvx-deploy/internal/deploy/providers/aws/tags"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/ec2"
	ec2types "github.com/aws/aws-sdk-go-v2/service/ec2/types"
	"github.com/aws/smithy-go"
)

type fakeEC2DescribeSG struct {
	groups []ec2types.SecurityGroup
}

func (f *fakeEC2DescribeSG) DescribeSecurityGroups(
	_ context.Context,
	_ *ec2.DescribeSecurityGroupsInput,
	_ ...func(*ec2.Options),
) (*ec2.DescribeSecurityGroupsOutput, error) {
	return &ec2.DescribeSecurityGroupsOutput{SecurityGroups: f.groups}, nil
}

func TestDiscoverProjectSecurityGroupIDsInVPC_IncompleteTags(t *testing.T) {
	t.Parallel()

	pid := "prj-test1234"
	client := &fakeEC2DescribeSG{
		groups: []ec2types.SecurityGroup{
			{
				GroupId:   aws.String("sg-default"),
				GroupName: aws.String("default"),
			},
			{
				GroupId:   aws.String("sg-worker"),
				GroupName: aws.String("lvx-prj-test1234-model-staging"),
				Tags: []ec2types.Tag{
					{Key: aws.String("lvx-deploy:managed"), Value: aws.String("true")},
					{Key: aws.String("lvx-deploy:project_id"), Value: aws.String(pid)},
				},
			},
			{
				GroupId:   aws.String("sg-other"),
				GroupName: aws.String("other"),
				Tags: []ec2types.Tag{
					{Key: aws.String(awstags.KeyManaged), Value: aws.String("true")},
					{Key: aws.String(awstags.KeyProjectID), Value: aws.String("prj-other")},
				},
			},
			{
				GroupId:   aws.String("sg-network"),
				GroupName: aws.String("lvx-prj-test1234-edge-alb-sg"),
				Tags: []ec2types.Tag{
					{Key: aws.String(awstags.KeyManaged), Value: aws.String("true")},
					{Key: aws.String(awstags.KeyProjectID), Value: aws.String(pid)},
					{Key: aws.String(awstags.KeyComponent), Value: aws.String("network")},
				},
			},
			{
				GroupId:   aws.String("sg-shared-build"),
				GroupName: aws.String("lvx-prj-test1234-shared-build"),
				Tags: []ec2types.Tag{
					{Key: aws.String(awstags.KeyManaged), Value: aws.String("true")},
					{Key: aws.String(awstags.KeyProjectID), Value: aws.String(pid)},
					{Key: aws.String(awstags.Key("lifecycle")), Value: aws.String("ephemeral")},
				},
			},
		},
	}

	ids, err := discoverProjectSecurityGroupIDsInVPC(context.Background(), client, "vpc-1", pid, nil)
	if err != nil {
		t.Fatalf("discoverProjectSecurityGroupIDsInVPC: %v", err)
	}
	if len(ids) != 2 || ids[0] != "sg-worker" || ids[1] != "sg-shared-build" {
		t.Fatalf("ids = %#v", ids)
	}
}

type fakeEC2DeleteSG struct {
	dependencyFailures int
	calls              int
}

func (f *fakeEC2DeleteSG) DeleteSecurityGroup(
	_ context.Context,
	_ *ec2.DeleteSecurityGroupInput,
	_ ...func(*ec2.Options),
) (*ec2.DeleteSecurityGroupOutput, error) {
	f.calls++
	if f.calls <= f.dependencyFailures {
		return nil, &smithy.GenericAPIError{Code: "DependencyViolation", Message: "ENI still detaching"}
	}
	return &ec2.DeleteSecurityGroupOutput{}, nil
}

func TestDeleteWorkerSecurityGroupAllowsSlowENIDetach(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		client := &fakeEC2DeleteSG{dependencyFailures: 13}
		start := time.Now()
		if err := deleteWorkerSecurityGroupWithRetrySettings(t.Context(), client, "sg-worker", 14, 0); err != nil {
			t.Fatalf("deleteWorkerSecurityGroupWithRetrySettings: %v", err)
		}
		if client.calls != 14 {
			t.Fatalf("DeleteSecurityGroup calls = %d, want 14", client.calls)
		}
		if elapsed := time.Since(start); elapsed != 0 {
			t.Fatalf("zero retry delay took %s", elapsed)
		}
	})
}
