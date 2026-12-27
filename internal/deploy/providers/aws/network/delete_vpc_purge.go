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

	"lvx-deploy/internal/awsapierr"
	awstags "lvx-deploy/internal/deploy/providers/aws/tags"
	"lvx-deploy/internal/types/common"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/ec2"
	ec2types "github.com/aws/aws-sdk-go-v2/service/ec2/types"
)

func ec2ResourceTagsToMap(tags []ec2types.Tag) map[string]string {
	if len(tags) == 0 {
		return nil
	}
	out := make(map[string]string, len(tags))
	for _, tag := range tags {
		if tag.Key == nil || tag.Value == nil {
			continue
		}
		out[awstags.NormalizeTagKey(*tag.Key)] = *tag.Value
	}
	return out
}

// ensureVpcDependenciesRemoved deletes project security groups and non-main route tables
// still present in the VPC so DeleteVpc can succeed.
func (d *Deployer) ensureVpcDependenciesRemoved(ctx context.Context) error {
	if d.state.VPCId == "" {
		return nil
	}
	if err := d.discoverManagedSecurityGroupsInVPC(ctx); err != nil {
		return err
	}

	ec2Client, err := d.ec2DeleteClient()
	if err != nil {
		return err
	}

	for _, groupID := range securityGroupIDsForDelete(d) {
		if groupID == "" {
			continue
		}
		exists, err := d.ensureEC2ResourceManaged(ctx, groupID, "security group")
		if err != nil {
			return err
		}
		if !exists {
			continue
		}
		if err := d.deleteSecurityGroupWithRetry(ctx, ec2Client, groupID, "security group"); err != nil {
			return err
		}
	}

	if err := d.deleteNonMainRouteTablesInVPC(ctx, ec2Client); err != nil {
		return err
	}

	return nil
}

func (d *Deployer) deleteNonMainRouteTablesInVPC(ctx context.Context, ec2Client EC2DeleteAPI) error {
	out, err := ec2Client.DescribeRouteTables(ctx, &ec2.DescribeRouteTablesInput{
		Filters: []ec2types.Filter{
			{Name: aws.String("vpc-id"), Values: []string{d.state.VPCId}},
		},
	})
	if err != nil {
		return fmt.Errorf("failed to describe route tables in vpc %s: %w", d.state.VPCId, err)
	}

	projectID := d.provider.ProjectID()
	foundationDelete := d.network.Plan.Foundation.OnDeploy == common.ActionDelete

	for _, rt := range out.RouteTables {
		if rt.RouteTableId == nil {
			continue
		}
		routeTableID := *rt.RouteTableId
		if routeTableIsMain(rt) {
			continue
		}
		tagMap := ec2ResourceTagsToMap(rt.Tags)
		if !foundationDelete {
			if !awstags.BelongsToDeployProject(tagMap, projectID) {
				continue
			}
		}

		for _, assoc := range rt.Associations {
			if assoc.RouteTableAssociationId == nil || assoc.Main != nil && *assoc.Main {
				continue
			}
			_, err := ec2Client.DisassociateRouteTable(ctx, &ec2.DisassociateRouteTableInput{
				AssociationId: assoc.RouteTableAssociationId,
			})
			if awsapierr.NotFound(err) {
				continue
			}
			if err != nil {
				return fmt.Errorf("failed to disassociate route table %s: %w", routeTableID, err)
			}
		}

		_, err := ec2Client.DeleteRouteTable(ctx, &ec2.DeleteRouteTableInput{
			RouteTableId: aws.String(routeTableID),
		})
		if awsapierr.NotFound(err) {
			continue
		}
		if err != nil {
			return fmt.Errorf("failed to delete route table %s: %w", routeTableID, err)
		}
	}

	return nil
}

func routeTableIsMain(rt ec2types.RouteTable) bool {
	for _, assoc := range rt.Associations {
		if assoc.Main != nil && *assoc.Main {
			return true
		}
	}
	return false
}
