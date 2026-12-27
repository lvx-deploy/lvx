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
	"lvx-deploy/internal/clioutput"
	"sort"
	"strings"
	"time"

	awstags "lvx-deploy/internal/deploy/providers/aws/tags"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/ec2"
	"github.com/aws/aws-sdk-go-v2/service/elasticloadbalancingv2"
	elbtypes "github.com/aws/aws-sdk-go-v2/service/elasticloadbalancingv2/types"
)

// createLoadBalancer creates an Application Load Balancer.
func (d *Deployer) createLoadBalancer(ctx context.Context) error {
	elbv2Client, err := d.elbEdgeClient()
	if err != nil {
		return err
	}

	ec2Client, err := d.ec2EdgeClient()
	if err != nil {
		return err
	}

	candidateSubnets := dedupeSubnetIDs(d.state.PublicSubnetIds)
	selectedSubnets, duplicateAZs, err := d.selectALBSubnetsByDistinctAZ(ctx, ec2Client, candidateSubnets)
	if err != nil {
		return err
	}
	if len(selectedSubnets) < len(candidateSubnets) {
		if len(duplicateAZs) > 0 {
			clioutput.WarnNotice(ctx, "Multiple public subnets map to the same AZ (%s); using %d of %d subnets (one per AZ) for ALB", strings.Join(duplicateAZs, ", "), len(selectedSubnets), len(candidateSubnets))
		} else {
			clioutput.WarnNotice(ctx, "Multiple public subnets map to the same AZ; using %d of %d subnets (one per AZ) for ALB", len(selectedSubnets), len(candidateSubnets))
		}
	}
	d.state.PublicSubnetIds = selectedSubnets

	// Determine scheme (internet-facing or internal)
	scheme := elbtypes.LoadBalancerSchemeEnumInternetFacing
	if !d.isPublicExposure() {
		scheme = elbtypes.LoadBalancerSchemeEnumInternal
	}

	// Create ALB
	lbName := networkEdgeALBName(d.provider.ProjectID())
	result, err := elbv2Client.CreateLoadBalancer(ctx, &elasticloadbalancingv2.CreateLoadBalancerInput{
		Name:          aws.String(lbName),
		Scheme:        scheme,
		Type:          elbtypes.LoadBalancerTypeEnumApplication,
		IpAddressType: elbtypes.IpAddressTypeIpv4,
		Subnets:       selectedSubnets,
		SecurityGroups: []string{
			d.state.ALBSGId,
		},
		Tags: awstags.ToELBV2Tags(
			awstags.WithName(
				d.lvxTagMap("alb", nil),
				lbName,
			),
		),
	})
	if err != nil {
		return fmt.Errorf("failed to create load balancer: %w", err)
	}

	if len(result.LoadBalancers) == 0 {
		return fmt.Errorf("no load balancer was created")
	}

	d.state.LoadBalancerArn = *result.LoadBalancers[0].LoadBalancerArn
	d.state.LoadBalancerName = aws.ToString(result.LoadBalancers[0].LoadBalancerName)
	d.state.LoadBalancerDNS = *result.LoadBalancers[0].DNSName

	// Wait for ALB to become active
	if err := d.waitForLoadBalancerActive(ctx); err != nil {
		return err
	}

	return nil
}

// waitForLoadBalancerActive waits for the load balancer to become active.
func (d *Deployer) waitForLoadBalancerActive(ctx context.Context) error {
	elbv2Client, err := d.elbEdgeClient()
	if err != nil {
		return err
	}

	maxAttempts := 30
	for i := 0; i < maxAttempts; i++ {
		result, err := elbv2Client.DescribeLoadBalancers(ctx, &elasticloadbalancingv2.DescribeLoadBalancersInput{
			LoadBalancerArns: []string{d.state.LoadBalancerArn},
		})
		if err != nil {
			return fmt.Errorf("failed to describe load balancer: %w", err)
		}

		if len(result.LoadBalancers) > 0 {
			state := result.LoadBalancers[0].State.Code
			if state == elbtypes.LoadBalancerStateEnumActive {
				return nil
			}
			if state == elbtypes.LoadBalancerStateEnumFailed {
				return fmt.Errorf("load balancer entered failed state")
			}
		}

		time.Sleep(10 * time.Second)
	}

	return fmt.Errorf("timeout waiting for load balancer to become active")
}

type subnetDescribeAPI interface {
	DescribeSubnets(context.Context, *ec2.DescribeSubnetsInput, ...func(*ec2.Options)) (*ec2.DescribeSubnetsOutput, error)
}

func (d *Deployer) selectALBSubnetsByDistinctAZ(ctx context.Context, ec2Client subnetDescribeAPI, subnetIDs []string) ([]string, []string, error) {
	if len(subnetIDs) < 2 {
		return nil, nil, fmt.Errorf("need at least 2 candidate public subnets to create ALB, got %d", len(subnetIDs))
	}

	out, err := ec2Client.DescribeSubnets(ctx, &ec2.DescribeSubnetsInput{SubnetIds: subnetIDs})
	if err != nil {
		return nil, nil, fmt.Errorf("failed to validate ALB subnets by availability zone: %w", err)
	}

	azBySubnet := make(map[string]string, len(out.Subnets))
	for _, subnet := range out.Subnets {
		if subnet.SubnetId == nil || subnet.AvailabilityZone == nil {
			continue
		}
		azBySubnet[*subnet.SubnetId] = *subnet.AvailabilityZone
	}

	selected := selectDistinctAZSubnets(subnetIDs, azBySubnet)
	if len(selected) < 2 {
		return nil, nil, fmt.Errorf("need at least 2 public subnets in distinct availability zones for ALB; got %d distinct AZ subnet(s)", len(selected))
	}

	duplicateAZs := duplicateAZsFromSubnets(subnetIDs, azBySubnet)

	return selected, duplicateAZs, nil
}

func duplicateAZsFromSubnets(subnetIDs []string, azBySubnet map[string]string) []string {
	azCounts := make(map[string]int, len(subnetIDs))
	for _, subnetID := range subnetIDs {
		az := azBySubnet[subnetID]
		if az == "" {
			continue
		}
		azCounts[az]++
	}

	duplicates := make([]string, 0, len(azCounts))
	for az, count := range azCounts {
		if count > 1 {
			duplicates = append(duplicates, az)
		}
	}

	sort.Strings(duplicates)
	return duplicates
}

func selectDistinctAZSubnets(subnetIDs []string, azBySubnet map[string]string) []string {
	selected := make([]string, 0, len(subnetIDs))
	seenAZ := make(map[string]struct{}, len(subnetIDs))

	for _, subnetID := range subnetIDs {
		az := azBySubnet[subnetID]
		if az == "" {
			continue
		}
		if _, exists := seenAZ[az]; exists {
			continue
		}

		seenAZ[az] = struct{}{}
		selected = append(selected, subnetID)
	}

	return selected
}

func dedupeSubnetIDs(subnetIDs []string) []string {
	seen := make(map[string]struct{}, len(subnetIDs))
	result := make([]string, 0, len(subnetIDs))
	for _, subnetID := range subnetIDs {
		if subnetID == "" {
			continue
		}
		if _, exists := seen[subnetID]; exists {
			continue
		}
		seen[subnetID] = struct{}{}
		result = append(result, subnetID)
	}

	return result
}

// createListener creates a listener on the load balancer.
func (d *Deployer) createListener(ctx context.Context) error {
	elbv2Client, err := d.elbEdgeClient()
	if err != nil {
		return err
	}

	// Create listener on port 80 (HTTP)
	result, err := elbv2Client.CreateListener(ctx, &elasticloadbalancingv2.CreateListenerInput{
		LoadBalancerArn: aws.String(d.state.LoadBalancerArn),
		Protocol:        elbtypes.ProtocolEnumHttp,
		Port:            aws.Int32(80),
		DefaultActions: []elbtypes.Action{
			{
				Type: elbtypes.ActionTypeEnumFixedResponse,
				FixedResponseConfig: &elbtypes.FixedResponseActionConfig{
					StatusCode:  aws.String("404"),
					ContentType: aws.String("text/plain"),
					MessageBody: aws.String("Not Found"),
				},
			},
		},
		Tags: awstags.ToELBV2Tags(d.lvxTagMap("listener", nil)),
	})
	if err != nil {
		return fmt.Errorf("failed to create listener: %w", err)
	}

	if len(result.Listeners) == 0 {
		return fmt.Errorf("no listener was created")
	}

	d.state.ListenerArn = *result.Listeners[0].ListenerArn

	return nil
}
