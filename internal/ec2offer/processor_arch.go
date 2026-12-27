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

package ec2offer

import (
	"context"
	"fmt"
	"strings"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/ec2"
	ec2types "github.com/aws/aws-sdk-go-v2/service/ec2/types"
)

// ProcessorArchitecture returns the sole supported CPU architecture for instanceType.
func ProcessorArchitecture(ctx context.Context, cfg aws.Config, instanceType string) (string, error) {
	return processorArchitecture(ctx, ec2.NewFromConfig(cfg), strings.TrimSpace(instanceType))
}

func processorArchitecture(ctx context.Context, api instanceTypesAPI, instanceType string) (string, error) {
	instanceType = strings.ToLower(strings.TrimSpace(instanceType))
	if instanceType == "" {
		return "", fmt.Errorf("instance type is required")
	}
	out, err := api.DescribeInstanceTypes(ctx, &ec2.DescribeInstanceTypesInput{
		InstanceTypes: []ec2types.InstanceType{ec2types.InstanceType(instanceType)},
	})
	if err != nil {
		return "", err
	}
	if out == nil || len(out.InstanceTypes) == 0 {
		return "", fmt.Errorf("instance type %q was not found", instanceType)
	}
	info := out.InstanceTypes[0]
	if info.ProcessorInfo == nil {
		return "", fmt.Errorf("instance type %q has no processor info", instanceType)
	}
	archs := info.ProcessorInfo.SupportedArchitectures
	if len(archs) != 1 {
		return "", fmt.Errorf("instance type %q has unsupported architecture set %v", instanceType, archs)
	}
	arch := string(archs[0])
	switch arch {
	case "x86_64", "arm64":
		return arch, nil
	default:
		return "", fmt.Errorf("instance type %q has unsupported architecture %q", instanceType, arch)
	}
}
