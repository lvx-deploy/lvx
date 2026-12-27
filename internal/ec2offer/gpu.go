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
	"sort"
	"strings"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/ec2"
	ec2types "github.com/aws/aws-sdk-go-v2/service/ec2/types"
)

// DefaultGPU is the built-in image instance type. Its shape is fixed because
// DescribeInstanceTypes in a region that does not offer g5.xlarge rejects that ID.
var DefaultGPU = GPUShape{
	Type:         "g5.xlarge",
	Manufacturer: "NVIDIA",
	GPUModel:     "A10G",
	GPUCount:     1,
	GPUMemoryMiB: 22888,
	VCPU:         4,
}

// GPUShape is the hardware used to rank instance types against DefaultGPU.
// Architecture is the sole EC2 processor architecture when DescribeInstanceTypes reported one.
type GPUShape struct {
	Type         string
	Manufacturer string
	GPUModel     string
	GPUCount     int
	GPUMemoryMiB int
	VCPU         int
	Architecture string
}

// Summary renders a short hardware label such as "1× T4, 16 GiB" or "8× H100, 640 GiB".
func (s GPUShape) Summary() string {
	model := s.GPUModel
	if model == "" {
		model = "GPU"
	}
	return fmt.Sprintf("%d× %s, %d GiB", s.GPUCount, model, roundedGiB(s.GPUCount*s.GPUMemoryMiB))
}

// FarFrom reports a substitute that is a different GPU count or more than double the target memory per GPU.
func (s GPUShape) FarFrom(target GPUShape) bool {
	if s.GPUCount != target.GPUCount {
		return true
	}
	return target.GPUMemoryMiB > 0 && s.GPUMemoryMiB > target.GPUMemoryMiB*2
}

// NotOfferedMessage describes a missing instance type. When shapes are known, it names
// the closest NVIDIA GPUs. Otherwise it names up to five g* and p* IDs from offered.
func NotOfferedMessage(requested, region string, shapes []GPUShape, offered map[string]struct{}) string {
	msg := fmt.Sprintf("%s is not offered in %s.", requested, region)
	ranked := RankedNVIDIA(shapes, DefaultGPU)
	if len(ranked) > 0 {
		parts := make([]string, 0, 5)
		for _, shape := range ranked {
			if len(parts) == 5 {
				break
			}
			parts = append(parts, fmt.Sprintf("%s (%s)", shape.Type, shape.Summary()))
		}
		return msg + "\nClosest NVIDIA GPUs offered there: " + strings.Join(parts, ", ") + "."
	}
	ids := gpuCandidateIDs(offered)
	if len(ids) > 5 {
		ids = ids[:5]
	}
	if len(ids) == 0 {
		return msg + "\nNo NVIDIA GPU instance type is offered in this region."
	}
	return msg + "\nGPU instance types offered there include " + strings.Join(ids, ", ") + "."
}

// RankedNVIDIA returns NVIDIA GPU shapes ordered by closeness to target.
func RankedNVIDIA(shapes []GPUShape, target GPUShape) []GPUShape {
	out := make([]GPUShape, 0, len(shapes))
	for _, shape := range shapes {
		if !strings.EqualFold(shape.Manufacturer, "NVIDIA") || shape.GPUCount < 1 || shape.GPUMemoryMiB < 1 {
			continue
		}
		out = append(out, shape)
	}
	sort.SliceStable(out, func(i, j int) bool {
		return closerGPU(out[i], out[j], target)
	})
	return out
}

func closerGPU(a, b, target GPUShape) bool {
	if d := cmpAbs(a.GPUCount, b.GPUCount, target.GPUCount); d != 0 {
		return d < 0
	}
	if d := cmpAbs(a.GPUMemoryMiB, b.GPUMemoryMiB, target.GPUMemoryMiB); d != 0 {
		return d < 0
	}
	if d := cmpAbs(a.VCPU, b.VCPU, target.VCPU); d != 0 {
		return d < 0
	}
	return a.Type < b.Type
}

func cmpAbs(a, b, target int) int {
	return absInt(a-target) - absInt(b-target)
}

func absInt(n int) int {
	if n < 0 {
		return -n
	}
	return n
}

func roundedGiB(mib int) int {
	if mib <= 0 {
		return 0
	}
	return (mib + 512) / 1024
}

type instanceTypesAPI interface {
	DescribeInstanceTypes(context.Context, *ec2.DescribeInstanceTypesInput, ...func(*ec2.Options)) (*ec2.DescribeInstanceTypesOutput, error)
}

// NVIDIAShapes returns NVIDIA GPU shapes for g* and p* IDs in offered.
func NVIDIAShapes(ctx context.Context, cfg aws.Config, offered map[string]struct{}) ([]GPUShape, error) {
	return describeNVIDIA(ctx, ec2.NewFromConfig(cfg), gpuCandidateIDs(offered))
}

func gpuCandidateIDs(offered map[string]struct{}) []string {
	ids := make([]string, 0)
	for id := range offered {
		id = strings.ToLower(strings.TrimSpace(id))
		if id == "" {
			continue
		}
		if strings.HasPrefix(id, "g") || strings.HasPrefix(id, "p") {
			ids = append(ids, id)
		}
	}
	sort.Strings(ids)
	return ids
}

func describeNVIDIA(ctx context.Context, api instanceTypesAPI, ids []string) ([]GPUShape, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	var shapes []GPUShape
	for start := 0; start < len(ids); start += 100 {
		end := start + 100
		if end > len(ids) {
			end = len(ids)
		}
		batch := make([]ec2types.InstanceType, end-start)
		for i, id := range ids[start:end] {
			batch[i] = ec2types.InstanceType(id)
		}
		var token *string
		for {
			out, err := api.DescribeInstanceTypes(ctx, &ec2.DescribeInstanceTypesInput{
				InstanceTypes: batch,
				NextToken:     token,
			})
			if err != nil {
				return nil, err
			}
			if out != nil {
				for _, info := range out.InstanceTypes {
					if shape, ok := shapeFromInfo(info); ok {
						shapes = append(shapes, shape)
					}
				}
			}
			if out == nil || out.NextToken == nil || strings.TrimSpace(*out.NextToken) == "" {
				break
			}
			token = out.NextToken
		}
	}
	return shapes, nil
}

func shapeFromInfo(info ec2types.InstanceTypeInfo) (GPUShape, bool) {
	if info.GpuInfo == nil {
		return GPUShape{}, false
	}
	for _, gpu := range info.GpuInfo.Gpus {
		if !strings.EqualFold(aws.ToString(gpu.Manufacturer), "NVIDIA") {
			continue
		}
		count := int(aws.ToInt32(gpu.Count))
		per := 0
		if gpu.MemoryInfo != nil {
			per = int(aws.ToInt32(gpu.MemoryInfo.SizeInMiB))
		}
		if per == 0 && count > 0 && info.GpuInfo.TotalGpuMemoryInMiB != nil {
			per = int(aws.ToInt32(info.GpuInfo.TotalGpuMemoryInMiB)) / count
		}
		if count < 1 || per < 1 {
			continue
		}
		vcpu := 0
		if info.VCpuInfo != nil {
			vcpu = int(aws.ToInt32(info.VCpuInfo.DefaultVCpus))
		}
		return GPUShape{
			Type:         string(info.InstanceType),
			Manufacturer: "NVIDIA",
			GPUModel:     aws.ToString(gpu.Name),
			GPUCount:     count,
			GPUMemoryMiB: per,
			VCPU:         vcpu,
			Architecture: soleProcessorArchitecture(info),
		}, true
	}
	return GPUShape{}, false
}

func soleProcessorArchitecture(info ec2types.InstanceTypeInfo) string {
	if info.ProcessorInfo == nil || len(info.ProcessorInfo.SupportedArchitectures) != 1 {
		return ""
	}
	switch arch := string(info.ProcessorInfo.SupportedArchitectures[0]); arch {
	case "x86_64", "arm64":
		return arch
	default:
		return ""
	}
}
