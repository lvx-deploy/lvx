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

	"lvx-deploy/internal/defaults"
	"lvx-deploy/internal/types"
	"lvx-deploy/internal/types/state"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/autoscaling"
	asgtypes "github.com/aws/aws-sdk-go-v2/service/autoscaling/types"
	"github.com/aws/aws-sdk-go-v2/service/ssm"
)

type fakeASGDescribe struct {
	groups map[string][]string
	err    error
}

func (f *fakeASGDescribe) DescribeAutoScalingGroups(_ context.Context, in *autoscaling.DescribeAutoScalingGroupsInput, _ ...func(*autoscaling.Options)) (*autoscaling.DescribeAutoScalingGroupsOutput, error) {
	if f.err != nil {
		return nil, f.err
	}
	out := &autoscaling.DescribeAutoScalingGroupsOutput{}
	for _, name := range in.AutoScalingGroupNames {
		ids := f.groups[name]
		g := asgtypes.AutoScalingGroup{AutoScalingGroupName: aws.String(name)}
		for _, id := range ids {
			g.Instances = append(g.Instances, asgtypes.Instance{
				InstanceId:     aws.String(id),
				LifecycleState: asgtypes.LifecycleStateInService,
			})
		}
		out.AutoScalingGroups = append(out.AutoScalingGroups, g)
	}
	return out, nil
}

type fakeSSMSend struct {
	last *ssm.SendCommandInput
	err  error
}

func (f *fakeSSMSend) SendCommand(_ context.Context, in *ssm.SendCommandInput, _ ...func(*ssm.Options)) (*ssm.SendCommandOutput, error) {
	f.last = in
	if f.err != nil {
		return nil, f.err
	}
	return &ssm.SendCommandOutput{}, nil
}

type fakeASGNameSrc struct{}

func (fakeASGNameSrc) serviceASGName(serviceID string) string {
	return defaults.ServiceAWSResourceName("prj-test", serviceID)
}

func TestProvider_serviceASGName_PrefersJournal(t *testing.T) {
	p := &Provider{project: &types.Project{
		ID: "prj-test",
		Services: []types.Service{{
			ID: "srv-1",
			State: types.ServiceState{
				DeployJournal: &state.AWSDeployJournal{
					Resources: map[string]state.AWSDeployResource{
						types.ResourceKeyServiceASG: {Name: "lvx-recorded-asg"},
					},
				},
			},
		}},
	}}
	if got := p.serviceASGName("srv-1"); got != "lvx-recorded-asg" {
		t.Fatalf("got %q", got)
	}
}

func TestReloadServiceAuthSidecars_SendsSSM(t *testing.T) {
	asg := &fakeASGDescribe{groups: map[string][]string{
		"lvx-prj-test-srv-1": {"i-aaa", "i-bbb"},
	}}
	ssmClient := &fakeSSMSend{}
	err := reloadServiceAuthSidecars(context.Background(), fakeASGNameSrc{}, asg, ssmClient, []string{"srv-1"})
	if err != nil {
		t.Fatal(err)
	}
	if ssmClient.last == nil {
		t.Fatal("expected SendCommand")
	}
	if len(ssmClient.last.InstanceIds) != 2 {
		t.Fatalf("instances=%v", ssmClient.last.InstanceIds)
	}
	cmds := ssmClient.last.Parameters["commands"]
	if len(cmds) != 1 || cmds[0] != authReloadShell {
		t.Fatalf("commands=%v", cmds)
	}
}

func TestReloadServiceAuthSidecars_NoInstances(t *testing.T) {
	asg := &fakeASGDescribe{groups: map[string][]string{}}
	ssmClient := &fakeSSMSend{}
	err := reloadServiceAuthSidecars(context.Background(), fakeASGNameSrc{}, asg, ssmClient, []string{"srv-missing"})
	if err != nil {
		t.Fatal(err)
	}
	if ssmClient.last != nil {
		t.Fatal("expected no SendCommand when no instances")
	}
}
