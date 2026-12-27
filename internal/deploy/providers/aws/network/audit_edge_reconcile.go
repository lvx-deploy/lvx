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

package network

import (
	"context"
	"fmt"

	"github.com/aws/aws-sdk-go-v2/service/ec2"
	"github.com/aws/aws-sdk-go-v2/service/elasticloadbalancingv2"
)

// reconcileEdgeAgainstAWS drops stale journal/state edge handles that no longer exist in AWS.
func (d *Deployer) reconcileEdgeAgainstAWS(ctx context.Context) error {
	ec2Client, err := d.ec2DeleteClient()
	if err != nil {
		return err
	}

	if d.state.ALBSGId != "" {
		exists, err := securityGroupExists(ctx, ec2Client, d.state.ALBSGId)
		if err != nil {
			return err
		}
		if !exists {
			d.state.ALBSGId = ""
		}
	}

	if d.state.BaseSGId != "" {
		exists, err := securityGroupExists(ctx, ec2Client, d.state.BaseSGId)
		if err != nil {
			return err
		}
		if !exists {
			d.state.BaseSGId = ""
		}
	}

	elbv2Client, err := d.elbv2DeleteClient()
	if err != nil {
		return err
	}

	if d.state.LoadBalancerArn != "" {
		exists, err := loadBalancerExists(ctx, elbv2Client, d.state.LoadBalancerArn)
		if err != nil {
			return err
		}
		if !exists {
			d.clearEdgeLoadBalancerState()
		}
	}

	if d.state.TargetGroupArn != "" {
		exists, err := targetGroupExists(ctx, elbv2Client, d.state.TargetGroupArn)
		if err != nil {
			return err
		}
		if !exists {
			d.state.TargetGroupArn = ""
		}
	}

	if d.state.ListenerArn != "" {
		exists, err := listenerExists(ctx, elbv2Client, d.state.ListenerArn)
		if err != nil {
			return err
		}
		if !exists {
			d.state.ListenerArn = ""
		}
	}

	if d.state.ListenerHTTPSArn != "" {
		exists, err := listenerExists(ctx, elbv2Client, d.state.ListenerHTTPSArn)
		if err != nil {
			return err
		}
		if !exists {
			d.state.ListenerHTTPSArn = ""
		}
	}

	return nil
}

func (d *Deployer) clearEdgeLoadBalancerState() {
	d.state.LoadBalancerArn = ""
	d.state.LoadBalancerName = ""
	d.state.LoadBalancerDNS = ""
	d.state.ListenerArn = ""
	d.state.ListenerHTTPSArn = ""
	d.state.TargetGroupArn = ""
	d.clearEdgeWAFState()
}

func securityGroupExists(ctx context.Context, client EC2DeleteAPI, sgID string) (bool, error) {
	return singleResourceExists(ctx, sgID,
		func(ctx context.Context, id string) (bool, error) {
			out, err := client.DescribeSecurityGroups(ctx, &ec2.DescribeSecurityGroupsInput{GroupIds: []string{id}})
			if err != nil {
				return false, err
			}
			return len(out.SecurityGroups) > 0, nil
		},
		func(err error) error {
			return fmt.Errorf("failed to describe security group %s: %w", sgID, err)
		},
	)
}

func loadBalancerExists(ctx context.Context, client ELBV2DeleteAPI, arn string) (bool, error) {
	return singleResourceExists(ctx, arn,
		func(ctx context.Context, id string) (bool, error) {
			out, err := client.DescribeLoadBalancers(ctx, &elasticloadbalancingv2.DescribeLoadBalancersInput{
				LoadBalancerArns: []string{id},
			})
			if err != nil {
				return false, err
			}
			return len(out.LoadBalancers) > 0, nil
		},
		func(err error) error {
			return fmt.Errorf("failed to describe load balancer %s: %w", arn, err)
		},
	)
}

func targetGroupExists(ctx context.Context, client ELBV2DeleteAPI, arn string) (bool, error) {
	return singleResourceExists(ctx, arn,
		func(ctx context.Context, id string) (bool, error) {
			out, err := client.DescribeTargetGroups(ctx, &elasticloadbalancingv2.DescribeTargetGroupsInput{
				TargetGroupArns: []string{id},
			})
			if err != nil {
				return false, err
			}
			return len(out.TargetGroups) > 0, nil
		},
		func(err error) error {
			return fmt.Errorf("failed to describe target group %s: %w", arn, err)
		},
	)
}

func listenerExists(ctx context.Context, client ELBV2DeleteAPI, arn string) (bool, error) {
	return singleResourceExists(ctx, arn,
		func(ctx context.Context, id string) (bool, error) {
			out, err := client.DescribeListeners(ctx, &elasticloadbalancingv2.DescribeListenersInput{
				ListenerArns: []string{id},
			})
			if err != nil {
				return false, err
			}
			return len(out.Listeners) > 0, nil
		},
		func(err error) error {
			return fmt.Errorf("failed to describe listener %s: %w", arn, err)
		},
	)
}
