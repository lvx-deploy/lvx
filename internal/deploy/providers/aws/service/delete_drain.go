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

package service

import (
	"context"
	"fmt"
	"lvx-deploy/internal/awsapierr"

	deploymeta "lvx-deploy/internal/deploy/deployment"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/ec2"
	ec2types "github.com/aws/aws-sdk-go-v2/service/ec2/types"
)

type ec2ENIDescribeAPI interface {
	DescribeNetworkInterfaces(ctx context.Context, params *ec2.DescribeNetworkInterfacesInput, optFns ...func(*ec2.Options)) (*ec2.DescribeNetworkInterfacesOutput, error)
}

// DescribeServiceDeleteDrain reports whether it is safe to tear down LT/TG/SG
// after an ASG ForceDelete. The ASG API can disappear while EC2 instances are
// still shutting down and ENIs remain attached to the service security group.
func DescribeServiceDeleteDrain(
	ctx context.Context,
	asgClient asgDescribeAPI,
	ec2Client ec2ENIDescribeAPI,
	asgName, securityGroupID string,
) (deploymeta.ServiceASGDeletionSnapshot, error) {
	snap, err := DescribeASGDeletion(ctx, asgClient, asgName)
	if err != nil {
		return snap, err
	}
	if !snap.Gone {
		return snap, nil
	}

	sgID := securityGroupID
	if sgID == "" {
		return snap, nil
	}

	eniCount, err := countSecurityGroupENIs(ctx, ec2Client, sgID)
	if err != nil {
		return deploymeta.ServiceASGDeletionSnapshot{}, err
	}
	if eniCount == 0 {
		snap.Summary = "deleted"
		return snap, nil
	}

	snap.Gone = false
	snap.InstanceCount = eniCount
	if eniCount == 1 {
		snap.Summary = "1 ENI still attached to security group"
	} else {
		snap.Summary = fmt.Sprintf("%d ENIs still attached to security group", eniCount)
	}
	return snap, nil
}

func countSecurityGroupENIs(ctx context.Context, ec2Client ec2ENIDescribeAPI, groupID string) (int, error) {
	out, err := ec2Client.DescribeNetworkInterfaces(ctx, &ec2.DescribeNetworkInterfacesInput{
		Filters: []ec2types.Filter{
			{Name: aws.String("group-id"), Values: []string{groupID}},
		},
	})
	if awsapierr.NotFound(err) {
		return 0, nil
	}
	if err != nil {
		return 0, fmt.Errorf("describe ENIs for security group %s: %w", groupID, err)
	}
	return len(out.NetworkInterfaces), nil
}
