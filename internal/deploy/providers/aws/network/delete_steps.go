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
	"time"

	"lvx-deploy/internal/awsapierr"
	"lvx-deploy/internal/deploy/providers/aws/artifacts"
	"lvx-deploy/internal/types/common"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/ec2"
	"github.com/aws/aws-sdk-go-v2/service/elasticloadbalancingv2"
)

var (
	deleteSecurityGroupMaxAttempts = 12
	deleteSecurityGroupRetryDelay  = 5 * time.Second
)

func (d *Deployer) deleteHTTPSListener(ctx context.Context) error {
	if d.state.ListenerHTTPSArn == "" {
		return nil
	}

	exists, err := d.ensureELBResourceManaged(ctx, d.state.ListenerHTTPSArn, "listener")
	if err != nil || !exists {
		return err
	}

	elbv2Client, err := d.elbv2DeleteClient()
	if err != nil {
		return err
	}
	_, err = elbv2Client.DeleteListener(ctx, &elasticloadbalancingv2.DeleteListenerInput{
		ListenerArn: aws.String(d.state.ListenerHTTPSArn),
	})
	if awsapierr.NotFound(err) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("failed to delete HTTPS listener: %w", err)
	}
	d.state.ListenerHTTPSArn = ""
	return nil
}

func (d *Deployer) deleteListener(ctx context.Context) error {
	if d.state.ListenerArn == "" {
		return nil
	}

	exists, err := d.ensureELBResourceManaged(ctx, d.state.ListenerArn, "listener")
	if err != nil || !exists {
		return err
	}

	elbv2Client, err := d.elbv2DeleteClient()
	if err != nil {
		return err
	}
	_, err = elbv2Client.DeleteListener(ctx, &elasticloadbalancingv2.DeleteListenerInput{
		ListenerArn: aws.String(d.state.ListenerArn),
	})
	if awsapierr.NotFound(err) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("failed to delete listener: %w", err)
	}

	return nil
}

func (d *Deployer) deleteLoadBalancer(ctx context.Context) error {
	if d.state.LoadBalancerArn == "" {
		return nil
	}

	exists, err := d.ensureELBResourceManaged(ctx, d.state.LoadBalancerArn, "load balancer")
	if err != nil || !exists {
		return err
	}

	elbv2Client, err := d.elbv2DeleteClient()
	if err != nil {
		return err
	}
	_, err = elbv2Client.DeleteLoadBalancer(ctx, &elasticloadbalancingv2.DeleteLoadBalancerInput{
		LoadBalancerArn: aws.String(d.state.LoadBalancerArn),
	})
	if awsapierr.NotFound(err) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("failed to delete load balancer: %w", err)
	}

	if err := d.waitForLoadBalancerDeleted(ctx); err != nil {
		return err
	}

	return nil
}

func (d *Deployer) waitForLoadBalancerDeleted(ctx context.Context) error {
	if d.state.LoadBalancerArn == "" {
		return nil
	}

	elbv2Client, err := d.elbv2DeleteClient()
	if err != nil {
		return err
	}
	maxAttempts := 30
	for i := 0; i < maxAttempts; i++ {
		_, err := elbv2Client.DescribeLoadBalancers(ctx, &elasticloadbalancingv2.DescribeLoadBalancersInput{
			LoadBalancerArns: []string{d.state.LoadBalancerArn},
		})
		if awsapierr.NotFound(err) {
			return nil
		}
		if err != nil {
			return fmt.Errorf("failed while waiting for load balancer deletion: %w", err)
		}

		time.Sleep(10 * time.Second)
	}

	return fmt.Errorf("timeout waiting for load balancer to be deleted")
}

func (d *Deployer) deleteTargetGroup(ctx context.Context) error {
	if d.state.TargetGroupArn == "" {
		return nil
	}

	exists, err := d.ensureELBResourceManaged(ctx, d.state.TargetGroupArn, "target group")
	if err != nil || !exists {
		return err
	}

	elbv2Client, err := d.elbv2DeleteClient()
	if err != nil {
		return err
	}
	_, err = elbv2Client.DeleteTargetGroup(ctx, &elasticloadbalancingv2.DeleteTargetGroupInput{
		TargetGroupArn: aws.String(d.state.TargetGroupArn),
	})
	if awsapierr.NotFound(err) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("failed to delete target group: %w", err)
	}

	return nil
}

func emptyManagedBucket(ctx context.Context, s3Client S3DeleteAPI, bucketName string) error {
	return artifacts.PaginatedDeleteObjects(ctx, s3Client, bucketName, "", artifacts.PaginatedDeleteOpts{
		NoSuchBucketOK: true,
	})
}

func (d *Deployer) deleteSecurityGroups(ctx context.Context) error {
	if d.network.Plan.Foundation.OnDeploy == common.ActionDelete {
		if err := d.discoverManagedSecurityGroupsInVPC(ctx); err != nil {
			return err
		}
	}

	ec2Client, err := d.ec2DeleteClient()
	if err != nil {
		return err
	}

	deleteGroup := func(groupID string, label string) error {
		if groupID == "" {
			return nil
		}

		exists, err := d.ensureEC2ResourceManaged(ctx, groupID, label)
		if err != nil || !exists {
			return err
		}

		return d.deleteSecurityGroupWithRetry(ctx, ec2Client, groupID, label)
	}

	groupIDs := securityGroupIDsForDelete(d)
	for _, groupID := range groupIDs {
		if err := deleteGroup(groupID, "security group"); err != nil {
			return err
		}
	}

	return nil
}

func securityGroupIDsForDelete(d *Deployer) []string {
	if d == nil || d.state == nil {
		return nil
	}
	if d.network.Plan.Foundation.OnDeploy == common.ActionDelete {
		ids := append([]string(nil), d.state.ManagedSecurityGroupIds...)
		if d.state.BaseSGId != "" {
			ids = mergeUniqueStrings(ids, []string{d.state.BaseSGId})
		}
		if d.state.ALBSGId != "" {
			ids = mergeUniqueStrings(ids, []string{d.state.ALBSGId})
		}
		return ids
	}

	ids := make([]string, 0, 2)
	if d.state.BaseSGId != "" {
		ids = append(ids, d.state.BaseSGId)
	}
	if d.state.ALBSGId != "" && d.state.ALBSGId != d.state.BaseSGId {
		ids = append(ids, d.state.ALBSGId)
	}
	return ids
}

func (d *Deployer) deleteSecurityGroupWithRetry(ctx context.Context, ec2Client EC2DeleteAPI, groupID string, label string) error {
	var lastErr error

	for attempt := 1; attempt <= deleteSecurityGroupMaxAttempts; attempt++ {
		if err := d.removeManagedSecurityGroupDependencies(ctx, ec2Client, groupID); err != nil {
			return fmt.Errorf("failed to prepare %s %s for deletion: %w", label, groupID, err)
		}

		_, err := ec2Client.DeleteSecurityGroup(ctx, &ec2.DeleteSecurityGroupInput{GroupId: aws.String(groupID)})
		if awsapierr.NotFound(err) {
			return nil
		}
		if err == nil {
			return nil
		}
		if !awsapierr.DependencyInUse(err) {
			return fmt.Errorf("failed to delete %s %s: %w", label, groupID, err)
		}

		lastErr = err
		if attempt == deleteSecurityGroupMaxAttempts {
			break
		}

		select {
		case <-ctx.Done():
			return fmt.Errorf("failed to delete %s %s: %w", label, groupID, ctx.Err())
		case <-time.After(deleteSecurityGroupRetryDelay):
		}
	}

	dependencyReport := d.securityGroupDependencyReport(ctx, ec2Client, groupID)
	if dependencyReport != "" {
		return fmt.Errorf("failed to delete %s %s after waiting for dependent resources to detach: %w (remaining dependencies: %s)", label, groupID, lastErr, dependencyReport)
	}

	return fmt.Errorf("failed to delete %s %s after waiting for dependent resources to detach: %w", label, groupID, lastErr)
}

func (d *Deployer) deleteRouteTables(ctx context.Context) error {
	if d.state.PublicRouteTableId == "" {
		return nil
	}

	ec2Client, err := d.ec2DeleteClient()
	if err != nil {
		return err
	}
	exists, err := d.ensureEC2ResourceManaged(ctx, d.state.PublicRouteTableId, "route table")
	if err != nil || !exists {
		return err
	}

	describeResult, err := ec2Client.DescribeRouteTables(ctx, &ec2.DescribeRouteTablesInput{
		RouteTableIds: []string{d.state.PublicRouteTableId},
	})
	if awsapierr.NotFound(err) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("failed to describe route table %s: %w", d.state.PublicRouteTableId, err)
	}
	if len(describeResult.RouteTables) == 0 {
		return nil
	}

	for _, assoc := range describeResult.RouteTables[0].Associations {
		if assoc.RouteTableAssociationId == nil || assoc.Main != nil && *assoc.Main {
			continue
		}

		_, err = ec2Client.DisassociateRouteTable(ctx, &ec2.DisassociateRouteTableInput{
			AssociationId: assoc.RouteTableAssociationId,
		})
		if awsapierr.NotFound(err) {
			continue
		}
		if err != nil {
			return fmt.Errorf("failed to disassociate route table %s: %w", d.state.PublicRouteTableId, err)
		}
	}

	_, err = ec2Client.DeleteRouteTable(ctx, &ec2.DeleteRouteTableInput{RouteTableId: aws.String(d.state.PublicRouteTableId)})
	if awsapierr.NotFound(err) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("failed to delete route table %s: %w", d.state.PublicRouteTableId, err)
	}

	return nil
}

func (d *Deployer) deletePrivateSubnets(ctx context.Context) error {
	return d.deleteSubnetIDs(ctx, d.state.PrivateSubnetIds, "private subnet")
}

func (d *Deployer) deletePublicSubnets(ctx context.Context) error {
	return d.deleteSubnetIDs(ctx, d.state.PublicSubnetIds, "public subnet")
}

func (d *Deployer) deleteSubnetIDs(ctx context.Context, subnetIDs []string, label string) error {
	ec2Client, err := d.ec2DeleteClient()
	if err != nil {
		return err
	}

	for _, subnetID := range subnetIDs {
		if subnetID == "" {
			continue
		}

		exists, err := d.ensureEC2ResourceManaged(ctx, subnetID, label)
		if err != nil {
			return err
		}
		if !exists {
			continue
		}

		_, err = ec2Client.DeleteSubnet(ctx, &ec2.DeleteSubnetInput{SubnetId: aws.String(subnetID)})
		if awsapierr.NotFound(err) {
			continue
		}
		if err != nil {
			return fmt.Errorf("failed to delete subnet %s: %w", subnetID, err)
		}
	}

	return nil
}

func (d *Deployer) detachAndDeleteInternetGateway(ctx context.Context) error {
	if d.network.Plan.Foundation.OnDeploy == common.ActionDelete {
		if err := d.discoverManagedInternetGateways(ctx); err != nil {
			return err
		}
	}

	igwIDs := internetGatewayIDsForDelete(d)
	if len(igwIDs) == 0 {
		return nil
	}

	ec2Client, err := d.ec2DeleteClient()
	if err != nil {
		return err
	}

	for _, igwID := range igwIDs {
		if err := d.detachAndDeleteSingleInternetGateway(ctx, ec2Client, igwID); err != nil {
			return err
		}
	}

	return nil
}

func internetGatewayIDsForDelete(d *Deployer) []string {
	if d == nil || d.state == nil {
		return nil
	}
	if d.network.Plan.Foundation.OnDeploy == common.ActionDelete {
		return append([]string(nil), d.state.ManagedInternetGatewayIds...)
	}
	if d.state.InternetGatewayId != "" {
		return []string{d.state.InternetGatewayId}
	}
	return nil
}

func (d *Deployer) detachAndDeleteSingleInternetGateway(ctx context.Context, ec2Client EC2DeleteAPI, igwID string) error {
	exists, err := d.ensureEC2ResourceManaged(ctx, igwID, "internet gateway")
	if err != nil || !exists {
		return err
	}

	out, err := ec2Client.DescribeInternetGateways(ctx, &ec2.DescribeInternetGatewaysInput{
		InternetGatewayIds: []string{igwID},
	})
	if awsapierr.NotFound(err) || (err == nil && len(out.InternetGateways) == 0) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("failed to describe internet gateway %s: %w", igwID, err)
	}

	for _, att := range out.InternetGateways[0].Attachments {
		vpcID := aws.ToString(att.VpcId)
		if vpcID == "" {
			continue
		}
		_, err = ec2Client.DetachInternetGateway(ctx, &ec2.DetachInternetGatewayInput{
			InternetGatewayId: aws.String(igwID),
			VpcId:             aws.String(vpcID),
		})
		if !awsapierr.NotFound(err) && err != nil {
			return fmt.Errorf("failed to detach internet gateway %s: %w", igwID, err)
		}
	}

	_, err = ec2Client.DeleteInternetGateway(ctx, &ec2.DeleteInternetGatewayInput{
		InternetGatewayId: aws.String(igwID),
	})
	if awsapierr.NotFound(err) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("failed to delete internet gateway %s: %w", igwID, err)
	}

	return nil
}

func (d *Deployer) deleteVPC(ctx context.Context) error {
	if d.state.VPCId == "" {
		return nil
	}

	ec2Client, err := d.ec2DeleteClient()
	if err != nil {
		return err
	}
	exists, err := d.ensureEC2ResourceManaged(ctx, d.state.VPCId, "vpc")
	if err != nil || !exists {
		return err
	}

	if err := d.ensureVpcDependenciesRemoved(ctx); err != nil {
		return fmt.Errorf("failed to clear vpc dependencies before delete: %w", err)
	}

	_, err = ec2Client.DeleteVpc(ctx, &ec2.DeleteVpcInput{VpcId: aws.String(d.state.VPCId)})
	if awsapierr.NotFound(err) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("failed to delete vpc %s: %w", d.state.VPCId, err)
	}

	return nil
}
