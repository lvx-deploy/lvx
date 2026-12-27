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
	"strings"

	awssdk "github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/ec2"

	"lvx-deploy/internal/deploy"
	"lvx-deploy/internal/ec2offer"
	"lvx-deploy/internal/types"
)

func (p *Provider) workerOfferingCheck(ctx context.Context, region string) workerOfferingCheck {
	return workerOfferingCheck{
		Region:        region,
		SubnetAZ:      subnetAZsFromProject(p.project),
		WithRequestID: deploy.Verbose(ctx),
		Lookup: func(ctx context.Context, instanceType string) ([]string, map[string]struct{}, []ec2offer.GPUShape, error) {
			return p.lookupWorkerOffering(ctx, region, instanceType)
		},
		ResolveSubnetAZ: func(ctx context.Context, ids []string) (map[string]string, error) {
			return p.describeSubnetAZs(ctx, region, ids)
		},
	}
}

func subnetAZsFromProject(project *types.Project) map[string]string {
	out := map[string]string{}
	if project == nil || project.Network == nil || project.Network.State.AWS == nil {
		return out
	}
	for _, sn := range project.Network.State.AWS.Foundation.Subnets {
		id := strings.TrimSpace(sn.ID)
		az := strings.TrimSpace(sn.AvailabilityZone)
		if id == "" || az == "" {
			continue
		}
		out[id] = az
	}
	return out
}

func (p *Provider) lookupWorkerOffering(ctx context.Context, region, instanceType string) ([]string, map[string]struct{}, []ec2offer.GPUShape, error) {
	cfg := p.config.Copy()
	cfg.Region = region
	zones, err := ec2offer.Zones(ctx, cfg, instanceType)
	if err != nil {
		return nil, nil, nil, err
	}
	types, err := ec2offer.InstanceTypes(ctx, cfg)
	if err != nil {
		return zones, nil, nil, nil
	}
	shapes, err := ec2offer.NVIDIAShapes(ctx, cfg, types)
	if err != nil {
		return zones, types, nil, nil
	}
	return zones, types, shapes, nil
}

func (p *Provider) describeSubnetAZs(ctx context.Context, region string, ids []string) (map[string]string, error) {
	if len(ids) == 0 {
		return map[string]string{}, nil
	}
	client := ec2.NewFromConfig(p.config, func(opts *ec2.Options) {
		opts.Region = region
	})
	out, err := client.DescribeSubnets(ctx, &ec2.DescribeSubnetsInput{SubnetIds: ids})
	if err != nil {
		return nil, fmt.Errorf("DescribeSubnets failed: %w", err)
	}
	found := map[string]string{}
	if out == nil {
		return found, nil
	}
	for _, sn := range out.Subnets {
		id := strings.TrimSpace(awssdk.ToString(sn.SubnetId))
		az := strings.TrimSpace(awssdk.ToString(sn.AvailabilityZone))
		if id == "" || az == "" {
			continue
		}
		found[id] = az
	}
	return found, nil
}
