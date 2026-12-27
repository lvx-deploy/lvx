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
	"testing"

	"github.com/aws/aws-sdk-go-v2/service/ec2"
	ec2types "github.com/aws/aws-sdk-go-v2/service/ec2/types"
)

type fakeInstanceTypesAPI struct {
	types []ec2types.InstanceTypeInfo
	err   error
}

func (f *fakeInstanceTypesAPI) DescribeInstanceTypes(context.Context, *ec2.DescribeInstanceTypesInput, ...func(*ec2.Options)) (*ec2.DescribeInstanceTypesOutput, error) {
	if f.err != nil {
		return nil, f.err
	}
	return &ec2.DescribeInstanceTypesOutput{InstanceTypes: f.types}, nil
}

func TestProcessorArchitecture_X86(t *testing.T) {
	api := &fakeInstanceTypesAPI{types: []ec2types.InstanceTypeInfo{{
		InstanceType: ec2types.InstanceTypeG5Xlarge,
		ProcessorInfo: &ec2types.ProcessorInfo{
			SupportedArchitectures: []ec2types.ArchitectureType{ec2types.ArchitectureTypeX8664},
		},
	}}}
	got, err := processorArchitecture(context.Background(), api, "g5.xlarge")
	if err != nil || got != "x86_64" {
		t.Fatalf("processorArchitecture() = %q, %v", got, err)
	}
}

func TestProcessorArchitecture_Arm64(t *testing.T) {
	api := &fakeInstanceTypesAPI{types: []ec2types.InstanceTypeInfo{{
		InstanceType: ec2types.InstanceTypeG5gXlarge,
		ProcessorInfo: &ec2types.ProcessorInfo{
			SupportedArchitectures: []ec2types.ArchitectureType{ec2types.ArchitectureTypeArm64},
		},
	}}}
	got, err := processorArchitecture(context.Background(), api, "g5g.xlarge")
	if err != nil || got != "arm64" {
		t.Fatalf("processorArchitecture() = %q, %v", got, err)
	}
}

func TestProcessorArchitecture_MultipleRejected(t *testing.T) {
	api := &fakeInstanceTypesAPI{types: []ec2types.InstanceTypeInfo{{
		ProcessorInfo: &ec2types.ProcessorInfo{
			SupportedArchitectures: []ec2types.ArchitectureType{
				ec2types.ArchitectureTypeX8664,
				ec2types.ArchitectureTypeArm64,
			},
		},
	}}}
	_, err := processorArchitecture(context.Background(), api, "g5.xlarge")
	if err == nil {
		t.Fatal("expected error for multiple architectures")
	}
}
