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
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/ec2"
	ec2types "github.com/aws/aws-sdk-go-v2/service/ec2/types"
)

const (
	routeTableDescribeMaxAttempts = 10
	routeTableDescribeRetryDelay  = 2 * time.Second
)

type ec2RoutingAPI interface {
	DescribeRouteTables(ctx context.Context, params *ec2.DescribeRouteTablesInput, optFns ...func(*ec2.Options)) (*ec2.DescribeRouteTablesOutput, error)
	CreateRoute(ctx context.Context, params *ec2.CreateRouteInput, optFns ...func(*ec2.Options)) (*ec2.CreateRouteOutput, error)
	AssociateRouteTable(ctx context.Context, params *ec2.AssociateRouteTableInput, optFns ...func(*ec2.Options)) (*ec2.AssociateRouteTableOutput, error)
	ReplaceRouteTableAssociation(ctx context.Context, params *ec2.ReplaceRouteTableAssociationInput, optFns ...func(*ec2.Options)) (*ec2.ReplaceRouteTableAssociationOutput, error)
}

type routeTableAssociation struct {
	RouteTableID  string
	AssociationID string
}

// findOrAdoptPublicRouteTable selects an existing public route table to reuse or repair.
// The bool is true when public routing is already complete.
func findOrAdoptPublicRouteTable(state *NetworkDeploymentState, routeTables []ec2types.RouteTable) (string, bool) {
	if state == nil {
		return "", false
	}

	rtID, ready := reconcilePublicRouteTable(state, routeTables)
	if ready {
		return rtID, true
	}

	igwID := state.InternetGatewayId
	if igwID == "" {
		return "", false
	}

	if state.PublicRouteTableId != "" {
		if _, ok := findRouteTable(routeTables, state.PublicRouteTableId); ok {
			return state.PublicRouteTableId, false
		}
	}

	for i := range routeTables {
		rt := &routeTables[i]
		if rt.RouteTableId == nil {
			continue
		}
		if routeTableHasIGWDefaultRoute(rt.Routes, igwID) {
			return *rt.RouteTableId, false
		}
	}

	return "", false
}

func ensureIGWDefaultRoute(ctx context.Context, client ec2RoutingAPI, routeTableID, igwID string) error {
	if routeTableID == "" || igwID == "" {
		return fmt.Errorf("route table and internet gateway are required to create default route")
	}

	out, err := describeRouteTableEventually(
		ctx,
		client,
		routeTableID,
		routeTableDescribeMaxAttempts,
		routeTableDescribeRetryDelay,
	)
	if err != nil {
		return fmt.Errorf("failed to describe route table %s: %w", routeTableID, err)
	}
	if len(out.RouteTables) > 0 && routeTableHasIGWDefaultRoute(out.RouteTables[0].Routes, igwID) {
		return nil
	}

	_, err = client.CreateRoute(ctx, &ec2.CreateRouteInput{
		RouteTableId:         aws.String(routeTableID),
		DestinationCidrBlock: aws.String("0.0.0.0/0"),
		GatewayId:            aws.String(igwID),
	})
	if err != nil {
		if awsapierr.HasCode(err, "RouteAlreadyExists") {
			return nil
		}
		return fmt.Errorf("failed to create route to internet gateway: %w", err)
	}
	return nil
}

func describeRouteTableEventually(
	ctx context.Context,
	client ec2RoutingAPI,
	routeTableID string,
	maxAttempts int,
	retryDelay time.Duration,
) (*ec2.DescribeRouteTablesOutput, error) {
	if maxAttempts < 1 {
		maxAttempts = 1
	}
	var lastErr error
	for attempt := 1; attempt <= maxAttempts; attempt++ {
		out, err := client.DescribeRouteTables(ctx, &ec2.DescribeRouteTablesInput{
			RouteTableIds: []string{routeTableID},
		})
		if err == nil {
			return out, nil
		}
		if !awsapierr.HasCode(err, "InvalidRouteTableID.NotFound") {
			return nil, err
		}
		lastErr = err
		if attempt == maxAttempts {
			break
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(retryDelay):
		}
	}
	return nil, lastErr
}

func subnetRouteTableAssociation(ctx context.Context, client ec2RoutingAPI, subnetID string) (routeTableAssociation, bool, error) {
	if subnetID == "" {
		return routeTableAssociation{}, false, nil
	}

	out, err := client.DescribeRouteTables(ctx, &ec2.DescribeRouteTablesInput{
		Filters: []ec2types.Filter{
			{Name: aws.String("association.subnet-id"), Values: []string{subnetID}},
		},
	})
	if err != nil {
		return routeTableAssociation{}, false, fmt.Errorf("failed to describe route table association for subnet %s: %w", subnetID, err)
	}

	for _, rt := range out.RouteTables {
		rtID := aws.ToString(rt.RouteTableId)
		for _, assoc := range rt.Associations {
			if assoc.Main != nil && *assoc.Main {
				continue
			}
			if aws.ToString(assoc.SubnetId) != subnetID {
				continue
			}
			return routeTableAssociation{
				RouteTableID:  rtID,
				AssociationID: aws.ToString(assoc.RouteTableAssociationId),
			}, true, nil
		}
	}

	return routeTableAssociation{}, false, nil
}

func ensureSubnetAssociatedToRouteTable(ctx context.Context, client ec2RoutingAPI, routeTableID, subnetID string) error {
	if routeTableID == "" || subnetID == "" {
		return fmt.Errorf("route table and subnet are required for association")
	}

	current, associated, err := subnetRouteTableAssociation(ctx, client, subnetID)
	if err != nil {
		return err
	}
	if associated && current.RouteTableID == routeTableID {
		return nil
	}
	if associated && current.AssociationID != "" {
		_, err = client.ReplaceRouteTableAssociation(ctx, &ec2.ReplaceRouteTableAssociationInput{
			AssociationId: aws.String(current.AssociationID),
			RouteTableId:  aws.String(routeTableID),
		})
		if err != nil {
			return fmt.Errorf("failed to replace route table association for subnet %s: %w", subnetID, err)
		}
		return nil
	}

	_, err = client.AssociateRouteTable(ctx, &ec2.AssociateRouteTableInput{
		RouteTableId: aws.String(routeTableID),
		SubnetId:     aws.String(subnetID),
	})
	if err != nil {
		if awsapierr.HasCode(err, "Resource.AlreadyAssociated") {
			current, associated, assocErr := subnetRouteTableAssociation(ctx, client, subnetID)
			if assocErr != nil {
				return assocErr
			}
			if associated && current.RouteTableID == routeTableID {
				return nil
			}
		}
		return fmt.Errorf("failed to associate route table %s with subnet %s: %w", routeTableID, subnetID, err)
	}
	return nil
}
