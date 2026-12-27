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
	"errors"
	"strings"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/ec2"
	ec2types "github.com/aws/aws-sdk-go-v2/service/ec2/types"
)

func TestRankedNVIDIA_PrefersClosestSingleGPU(t *testing.T) {
	ranked := RankedNVIDIA([]GPUShape{
		{Type: "p5.48xlarge", Manufacturer: "NVIDIA", GPUModel: "H100", GPUCount: 8, GPUMemoryMiB: 81920, VCPU: 192},
		{Type: "g4dn.2xlarge", Manufacturer: "NVIDIA", GPUModel: "T4", GPUCount: 1, GPUMemoryMiB: 16384, VCPU: 8},
		{Type: "g4dn.xlarge", Manufacturer: "NVIDIA", GPUModel: "T4", GPUCount: 1, GPUMemoryMiB: 16384, VCPU: 4},
		{Type: "g4ad.xlarge", Manufacturer: "AMD", GPUModel: "Radeon", GPUCount: 1, GPUMemoryMiB: 8192, VCPU: 4},
	}, DefaultGPU)
	if len(ranked) != 3 || ranked[0].Type != "g4dn.xlarge" || ranked[1].Type != "g4dn.2xlarge" || ranked[2].Type != "p5.48xlarge" {
		t.Fatalf("ranked = %#v", ranked)
	}
	if ranked[0].FarFrom(DefaultGPU) {
		t.Fatal("g4dn.xlarge should be a close substitute")
	}
	if !ranked[2].FarFrom(DefaultGPU) {
		t.Fatal("p5.48xlarge should be a large jump")
	}
	if ranked[0].Summary() != "1× T4, 16 GiB" || ranked[2].Summary() != "8× H100, 640 GiB" {
		t.Fatalf("summaries = %q %q", ranked[0].Summary(), ranked[2].Summary())
	}
	if DefaultGPU.Summary() != "1× A10G, 22 GiB" {
		t.Fatalf("default summary = %q", DefaultGPU.Summary())
	}
}

func TestNotOfferedMessage(t *testing.T) {
	withShapes := NotOfferedMessage("g5.xlarge", "us-west-1", []GPUShape{
		{Type: "g4dn.xlarge", Manufacturer: "NVIDIA", GPUModel: "T4", GPUCount: 1, GPUMemoryMiB: 16384, VCPU: 4},
		{Type: "p5.48xlarge", Manufacturer: "NVIDIA", GPUModel: "H100", GPUCount: 8, GPUMemoryMiB: 81920, VCPU: 192},
	}, nil)
	if !strings.Contains(withShapes, "g5.xlarge is not offered in us-west-1") || !strings.Contains(withShapes, "g4dn.xlarge (1× T4, 16 GiB)") {
		t.Fatalf("message = %s", withShapes)
	}
	if strings.Index(withShapes, "g4dn.xlarge") > strings.Index(withShapes, "p5.48xlarge") {
		t.Fatalf("closest GPU should be listed first: %s", withShapes)
	}

	idsOnly := NotOfferedMessage("g5.xlarge", "us-west-1", nil, map[string]struct{}{"g4dn.xlarge": {}, "t3.micro": {}})
	if !strings.Contains(idsOnly, "g4dn.xlarge") || strings.Contains(idsOnly, "t3.micro") {
		t.Fatalf("message = %s", idsOnly)
	}

	none := NotOfferedMessage("g5.xlarge", "us-west-1", nil, map[string]struct{}{"t3.micro": {}})
	if !strings.Contains(none, "No NVIDIA GPU instance type") {
		t.Fatalf("message = %s", none)
	}
}

func TestRankedNVIDIA_PrefersCloserLargeGPU(t *testing.T) {
	ranked := RankedNVIDIA([]GPUShape{
		{Type: "p5en.48xlarge", Manufacturer: "NVIDIA", GPUModel: "H200", GPUCount: 8, GPUMemoryMiB: 144384, VCPU: 192},
		{Type: "p5.48xlarge", Manufacturer: "NVIDIA", GPUModel: "H100", GPUCount: 8, GPUMemoryMiB: 81920, VCPU: 192},
	}, DefaultGPU)
	if len(ranked) != 2 || ranked[0].Type != "p5.48xlarge" {
		t.Fatalf("ranked = %#v", ranked)
	}
}

type fakeInstanceTypes struct {
	out ec2.DescribeInstanceTypesOutput
	err error
}

func (f *fakeInstanceTypes) DescribeInstanceTypes(context.Context, *ec2.DescribeInstanceTypesInput, ...func(*ec2.Options)) (*ec2.DescribeInstanceTypesOutput, error) {
	if f.err != nil {
		return nil, f.err
	}
	return &f.out, nil
}

func TestDescribeNVIDIA_KeepsNVIDIA(t *testing.T) {
	api := &fakeInstanceTypes{out: ec2.DescribeInstanceTypesOutput{
		InstanceTypes: []ec2types.InstanceTypeInfo{
			{
				InstanceType:  ec2types.InstanceTypeG4dnXlarge,
				ProcessorInfo: &ec2types.ProcessorInfo{SupportedArchitectures: []ec2types.ArchitectureType{ec2types.ArchitectureTypeX8664}},
				VCpuInfo:      &ec2types.VCpuInfo{DefaultVCpus: aws.Int32(4)},
				GpuInfo: &ec2types.GpuInfo{Gpus: []ec2types.GpuDeviceInfo{{
					Name:         aws.String("T4"),
					Manufacturer: aws.String("NVIDIA"),
					Count:        aws.Int32(1),
					MemoryInfo:   &ec2types.GpuDeviceMemoryInfo{SizeInMiB: aws.Int32(16384)},
				}}},
			},
			{
				InstanceType: "g4ad.xlarge",
				GpuInfo: &ec2types.GpuInfo{Gpus: []ec2types.GpuDeviceInfo{{
					Name:         aws.String("Radeon Pro V520"),
					Manufacturer: aws.String("AMD"),
					Count:        aws.Int32(1),
					MemoryInfo:   &ec2types.GpuDeviceMemoryInfo{SizeInMiB: aws.Int32(8192)},
				}}},
			},
		},
	}}
	got, err := describeNVIDIA(context.Background(), api, []string{"g4ad.xlarge", "g4dn.xlarge"})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].Type != "g4dn.xlarge" || got[0].GPUModel != "T4" || got[0].VCPU != 4 || got[0].Architecture != "x86_64" {
		t.Fatalf("shapes = %#v", got)
	}
}

func TestDescribeNVIDIA_Error(t *testing.T) {
	_, err := describeNVIDIA(context.Background(), &fakeInstanceTypes{err: errors.New("boom")}, []string{"g4dn.xlarge"})
	if err == nil || err.Error() != "boom" {
		t.Fatalf("err = %v", err)
	}
}
