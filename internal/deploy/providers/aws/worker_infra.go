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
	"fmt"
	"lvx-deploy/internal/awsapierr"
	"strings"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/ec2"
)

// ensureProjectWorkerSG reuses a worker security group recorded in state when it still
// exists in the network VPC; otherwise it creates (or finds) one by worker name.
func (p *Provider) ensureProjectWorkerSG(ctx context.Context, region, workerName, vpcID, existingSGID string) (string, error) {
	existingSGID = strings.TrimSpace(existingSGID)
	if existingSGID != "" {
		valid, err := p.workerSecurityGroupValidInVPC(ctx, region, existingSGID, vpcID)
		if err != nil {
			return "", fmt.Errorf("failed to validate worker security group %s: %w", existingSGID, err)
		}
		if valid {
			return existingSGID, nil
		}
	}

	sgID, err := p.createProjectWorkerSG(ctx, region, workerName, vpcID)
	if err != nil {
		return "", err
	}
	return sgID, nil
}

func (p *Provider) workerSecurityGroupValidInVPC(ctx context.Context, region, sgID, vpcID string) (bool, error) {
	ec2Client := ec2.NewFromConfig(p.config, func(opts *ec2.Options) {
		opts.Region = region
	})

	out, err := ec2Client.DescribeSecurityGroups(ctx, &ec2.DescribeSecurityGroupsInput{
		GroupIds: []string{sgID},
	})
	if err != nil {
		if awsapierr.HasCode(err, "InvalidGroup.NotFound") {
			return false, nil
		}
		return false, err
	}
	if len(out.SecurityGroups) == 0 {
		return false, nil
	}
	return aws.ToString(out.SecurityGroups[0].VpcId) == vpcID, nil
}
