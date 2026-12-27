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

// Package ec2offer reads which EC2 instance types a region currently offers.
package ec2offer

import (
	"context"
	"fmt"
	"sort"
	"strings"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/ec2"
	ec2types "github.com/aws/aws-sdk-go-v2/service/ec2/types"
)

type offeringsAPI interface {
	DescribeInstanceTypeOfferings(context.Context, *ec2.DescribeInstanceTypeOfferingsInput, ...func(*ec2.Options)) (*ec2.DescribeInstanceTypeOfferingsOutput, error)
}

// InstanceTypes returns instance type IDs offered in cfg.Region.
func InstanceTypes(ctx context.Context, cfg aws.Config) (map[string]struct{}, error) {
	return instanceTypes(ctx, ec2.NewFromConfig(cfg), cfg.Region)
}

// Zones returns availability zone names in cfg.Region that offer instanceType.
func Zones(ctx context.Context, cfg aws.Config, instanceType string) ([]string, error) {
	return zones(ctx, ec2.NewFromConfig(cfg), cfg.Region, instanceType)
}

func instanceTypes(ctx context.Context, api offeringsAPI, region string) (map[string]struct{}, error) {
	region = strings.TrimSpace(region)
	if region == "" {
		return nil, fmt.Errorf("region is required")
	}

	offered := map[string]struct{}{}
	var token *string
	for {
		out, err := api.DescribeInstanceTypeOfferings(ctx, &ec2.DescribeInstanceTypeOfferingsInput{
			LocationType: ec2types.LocationTypeRegion,
			Filters: []ec2types.Filter{{
				Name:   aws.String("location"),
				Values: []string{region},
			}},
			MaxResults: aws.Int32(100),
			NextToken:  token,
		})
		if err != nil {
			return nil, err
		}
		if out == nil {
			return offered, nil
		}
		for _, offering := range out.InstanceTypeOfferings {
			if offering.InstanceType == "" {
				continue
			}
			offered[string(offering.InstanceType)] = struct{}{}
		}
		if out.NextToken == nil || strings.TrimSpace(*out.NextToken) == "" {
			return offered, nil
		}
		token = out.NextToken
	}
}

func zones(ctx context.Context, api offeringsAPI, region, instanceType string) ([]string, error) {
	region = strings.TrimSpace(region)
	instanceType = strings.TrimSpace(instanceType)
	if region == "" {
		return nil, fmt.Errorf("region is required")
	}
	if instanceType == "" {
		return nil, fmt.Errorf("instance type is required")
	}

	seen := map[string]struct{}{}
	var token *string
	for {
		out, err := api.DescribeInstanceTypeOfferings(ctx, &ec2.DescribeInstanceTypeOfferingsInput{
			LocationType: ec2types.LocationTypeAvailabilityZone,
			Filters: []ec2types.Filter{{
				Name:   aws.String("instance-type"),
				Values: []string{instanceType},
			}},
			MaxResults: aws.Int32(100),
			NextToken:  token,
		})
		if err != nil {
			return nil, err
		}
		if out == nil {
			break
		}
		for _, offering := range out.InstanceTypeOfferings {
			az := strings.TrimSpace(aws.ToString(offering.Location))
			if az == "" {
				continue
			}
			seen[az] = struct{}{}
		}
		if out.NextToken == nil || strings.TrimSpace(*out.NextToken) == "" {
			break
		}
		token = out.NextToken
	}
	names := make([]string, 0, len(seen))
	for az := range seen {
		names = append(names, az)
	}
	sort.Strings(names)
	return names, nil
}
