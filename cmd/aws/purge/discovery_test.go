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
	"errors"
	"strings"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/cloudwatchlogs"
	logtypes "github.com/aws/aws-sdk-go-v2/service/cloudwatchlogs/types"
	"github.com/aws/aws-sdk-go-v2/service/ec2"
	ec2types "github.com/aws/aws-sdk-go-v2/service/ec2/types"
	"github.com/aws/aws-sdk-go-v2/service/ecr"
	ecrtypes "github.com/aws/aws-sdk-go-v2/service/ecr/types"
)

type fakeDiscovery struct{ fail bool }

func (f fakeDiscovery) DescribeSnapshots(_ context.Context, in *ec2.DescribeSnapshotsInput, _ ...func(*ec2.Options)) (*ec2.DescribeSnapshotsOutput, error) {
	if f.fail {
		return nil, errors.New("denied")
	}
	if len(in.SnapshotIds) != 0 {
		return &ec2.DescribeSnapshotsOutput{Snapshots: []ec2types.Snapshot{{SnapshotId: aws.String(in.SnapshotIds[0])}}}, nil
	}

	if in.NextToken != nil {
		return &ec2.DescribeSnapshotsOutput{Snapshots: []ec2types.Snapshot{{SnapshotId: aws.String("snap-wrong"), Tags: []ec2types.Tag{{Key: aws.String("lvx-deploy:managed"), Value: aws.String("true")}, {Key: aws.String("lvx-deploy:project_id"), Value: aws.String("prj-other123")}}}}}, nil
	}
	return &ec2.DescribeSnapshotsOutput{NextToken: aws.String("next"), Snapshots: []ec2types.Snapshot{{SnapshotId: aws.String("snap-good"), Tags: []ec2types.Tag{{Key: aws.String("lvx-deploy:managed"), Value: aws.String("true")}, {Key: aws.String("lvx-deploy:project_id"), Value: aws.String("prj-htd6bevg")}}}}}, nil
}
func (fakeDiscovery) DescribeLogGroups(_ context.Context, in *cloudwatchlogs.DescribeLogGroupsInput, _ ...func(*cloudwatchlogs.Options)) (*cloudwatchlogs.DescribeLogGroupsOutput, error) {
	if in.NextToken != nil {
		return &cloudwatchlogs.DescribeLogGroupsOutput{LogGroups: []logtypes.LogGroup{{LogGroupName: aws.String("/lvx-deploy/prj-htd6bevg/service/srv-one"), LogGroupArn: aws.String("arn:group")}}}, nil
	}
	return &cloudwatchlogs.DescribeLogGroupsOutput{NextToken: aws.String("next"), LogGroups: []logtypes.LogGroup{{LogGroupName: aws.String("/lvx-deploy/prj-htd6bevg2/not-this-project")}}}, nil
}

func (fakeDiscovery) ListTagsForResource(context.Context, *cloudwatchlogs.ListTagsForResourceInput, ...func(*cloudwatchlogs.Options)) (*cloudwatchlogs.ListTagsForResourceOutput, error) {
	return &cloudwatchlogs.ListTagsForResourceOutput{Tags: map[string]string{"lvx-deploy:managed": "true"}}, nil
}
func (fakeDiscovery) DescribePullThroughCacheRules(_ context.Context, _ *ecr.DescribePullThroughCacheRulesInput, _ ...func(*ecr.Options)) (*ecr.DescribePullThroughCacheRulesOutput, error) {
	return &ecr.DescribePullThroughCacheRulesOutput{PullThroughCacheRules: []ecrtypes.PullThroughCacheRule{{EcrRepositoryPrefix: aws.String("lvx-deploy/prj-htd6bevg/rt")}, {EcrRepositoryPrefix: aws.String("lvx-deploy/prj-other123/rt")}}}, nil
}
func TestAdditionalCandidatesPaginatesAndChecksOwnership(t *testing.T) {
	fake := fakeDiscovery{}
	got, err := additionalCandidates(context.Background(), "prj-htd6bevg", fake, fake, fake)
	if err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"snapshot\tsnap-good", "log_group\t/lvx-deploy/prj-htd6bevg/service/srv-one", "ecr_pull_through_rule\tlvx-deploy/prj-htd6bevg/rt"} {
		if _, ok := got[key]; !ok {
			t.Errorf("missing %q", key)
		}
	}
	if len(got) != 3 {
		t.Fatalf("unexpected findings: %v", got)
	}
}
func TestAdditionalCandidatesFailsOnIncompleteScan(t *testing.T) {
	fake := fakeDiscovery{fail: true}
	_, err := additionalCandidates(context.Background(), "prj-htd6bevg", fake, fake, fake)
	if err == nil || !strings.Contains(err.Error(), "denied") {
		t.Fatalf("expected scan failure, got %v", err)
	}
}
