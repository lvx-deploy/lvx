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

package staginginstance

import (
	"context"
	"fmt"
	"math"
	"sort"
	"strings"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/ec2"
	ec2types "github.com/aws/aws-sdk-go-v2/service/ec2/types"
	"lvx-deploy/internal/types"
)

// Discovery records an offered worker and its characteristics. Network and EBS
// values are baselines, not measured model-staging throughput.
type Discovery struct {
	Candidate    Candidate
	ZonesChecked bool
	Reason       string
}

type Candidate struct {
	InstanceType        string
	VCPUs               int32
	MemoryMiB           int64
	NetworkBaselineGbps float64
	EBSBaselineMbps     int32
}

type discoveryAPI interface {
	DescribeInstanceTypeOfferings(context.Context, *ec2.DescribeInstanceTypeOfferingsInput, ...func(*ec2.Options)) (*ec2.DescribeInstanceTypeOfferingsOutput, error)
	DescribeInstanceTypes(context.Context, *ec2.DescribeInstanceTypesInput, ...func(*ec2.Options)) (*ec2.DescribeInstanceTypesOutput, error)
}

// Discover finds an offered staging candidate without modifying the project or launching a worker.
func Discover(ctx context.Context, cfg aws.Config, project *types.Project) (Discovery, error) {
	return discover(ctx, ec2.NewFromConfig(cfg), cfg.Region, projectZones(project))
}

func discover(ctx context.Context, client discoveryAPI, region string, zones []string) (Discovery, error) {
	if strings.TrimSpace(region) == "" {
		return Discovery{}, fmt.Errorf("region is required for model staging discovery")
	}
	offered, err := discoverOfferings(ctx, client, region, zones)
	if err != nil {
		return Discovery{}, fmt.Errorf("read model staging worker offerings: %w", err)
	}
	// Avoid describing every regional type when a preferred worker is offered.
	var preferred []string
	for _, id := range offered {
		if IsPreferred(id) {
			preferred = append(preferred, id)
		}
	}
	infos, err := describeCandidates(ctx, client, preferred)
	if err != nil {
		return Discovery{}, fmt.Errorf("describe preferred model staging worker types: %w", err)
	}
	if len(rankCandidates(infos)) == 0 {
		infos, err = describeCandidates(ctx, client, offered)
	}
	if err != nil {
		return Discovery{}, fmt.Errorf("describe model staging worker types: %w", err)
	}
	ranked := rankCandidates(infos)
	if len(ranked) == 0 {
		scope := "region " + region
		if len(zones) > 0 {
			scope = "project public subnet zones " + strings.Join(zones, ", ")
		}
		return Discovery{}, fmt.Errorf("no suitable CPU-only model staging worker found in %s", scope)
	}
	reason := "highest-ranked eligible alternative by baseline network and EBS bandwidth, CPU, and memory"
	for _, preferred := range Candidates {
		if ranked[0].InstanceType == preferred {
			reason = "first eligible preferred type"
			break
		}
	}
	return Discovery{Candidate: ranked[0], ZonesChecked: len(zones) > 0, Reason: reason}, nil
}

// discoverOfferings checks project zones when known and otherwise uses regional
// offerings. A type offered in any one project zone is a viable candidate.
func discoverOfferings(ctx context.Context, client discoveryAPI, region string, zones []string) ([]string, error) {
	locationType := ec2types.LocationTypeRegion
	locations := []string{region}
	if len(zones) > 0 {
		locationType = ec2types.LocationTypeAvailabilityZone
		locations = zones
	}
	offered := map[string]struct{}{}
	var token *string
	for {
		out, err := client.DescribeInstanceTypeOfferings(ctx, &ec2.DescribeInstanceTypeOfferingsInput{
			LocationType: locationType, Filters: []ec2types.Filter{{Name: aws.String("location"), Values: locations}}, MaxResults: aws.Int32(100), NextToken: token,
		})
		if err != nil {
			return nil, err
		}
		if out == nil {
			return nil, fmt.Errorf("empty EC2 offerings response")
		}
		for _, row := range out.InstanceTypeOfferings {
			// Ignore rows outside the requested locations, even if a test double or
			// upstream response supplies them.
			location := strings.TrimSpace(aws.ToString(row.Location))
			for _, allowed := range locations {
				if location == allowed && row.InstanceType != "" {
					offered[string(row.InstanceType)] = struct{}{}
					break
				}
			}
		}
		if out.NextToken == nil || strings.TrimSpace(*out.NextToken) == "" {
			break
		}
		token = out.NextToken
	}
	ids := make([]string, 0, len(offered))
	for id := range offered {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	return ids, nil
}

func describeCandidates(ctx context.Context, client discoveryAPI, ids []string) ([]ec2types.InstanceTypeInfo, error) {
	var all []ec2types.InstanceTypeInfo
	for start := 0; start < len(ids); start += 100 {
		end := min(start+100, len(ids))
		batch := make([]ec2types.InstanceType, 0, end-start)
		for _, id := range ids[start:end] {
			batch = append(batch, ec2types.InstanceType(id))
		}
		allowed := make(map[string]bool, len(batch))
		for _, id := range batch {
			allowed[string(id)] = true
		}
		var token *string
		for {
			out, err := client.DescribeInstanceTypes(ctx, &ec2.DescribeInstanceTypesInput{InstanceTypes: batch, NextToken: token})
			if err != nil {
				return nil, err
			}
			if out == nil {
				return nil, fmt.Errorf("empty EC2 instance type response")
			}
			for _, info := range out.InstanceTypes {
				if allowed[string(info.InstanceType)] {
					all = append(all, info)
				}
			}
			if out.NextToken == nil || strings.TrimSpace(*out.NextToken) == "" {
				break
			}
			token = out.NextToken
		}
	}
	return all, nil
}

// candidateFromInfo uses intentionally bounded, conservative requirements. The
// thresholds are policy defaults, not claims of equivalent staging performance
// or pricing. Missing required metadata excludes a type from automatic selection.
func candidateFromInfo(info ec2types.InstanceTypeInfo) (Candidate, bool) {
	name := strings.TrimSpace(string(info.InstanceType))
	if !standardWorkerFamily(name) || info.BareMetal == nil || *info.BareMetal || info.BurstablePerformanceSupported == nil || *info.BurstablePerformanceSupported || info.GpuInfo != nil || info.FpgaInfo != nil || info.InferenceAcceleratorInfo != nil || info.NeuronInfo != nil || info.MediaAcceleratorInfo != nil {
		return Candidate{}, false
	}
	if info.ProcessorInfo == nil || !contains(info.ProcessorInfo.SupportedArchitectures, ec2types.ArchitectureTypeX8664) || !contains(info.SupportedUsageClasses, ec2types.UsageClassTypeOnDemand) || !contains(info.SupportedRootDeviceTypes, ec2types.RootDeviceTypeEbs) || !contains(info.SupportedVirtualizationTypes, ec2types.VirtualizationTypeHvm) {
		return Candidate{}, false
	}
	if info.VCpuInfo == nil || info.VCpuInfo.DefaultVCpus == nil || info.MemoryInfo == nil || info.MemoryInfo.SizeInMiB == nil {
		return Candidate{}, false
	}
	cpu, mem := *info.VCpuInfo.DefaultVCpus, *info.MemoryInfo.SizeInMiB
	if cpu < 8 || cpu > 16 || mem < 16384 || mem > 65536 {
		return Candidate{}, false
	}
	if info.NetworkInfo == nil || info.NetworkInfo.DefaultNetworkCardIndex == nil || info.NetworkInfo.EnaSupport == "" || info.NetworkInfo.EnaSupport == ec2types.EnaSupportUnsupported {
		return Candidate{}, false
	}
	var network *float64
	for _, card := range info.NetworkInfo.NetworkCards {
		if card.NetworkCardIndex != nil && *card.NetworkCardIndex == *info.NetworkInfo.DefaultNetworkCardIndex {
			network = card.BaselineBandwidthInGbps
			break
		}
	}
	if network == nil || math.IsNaN(*network) || math.IsInf(*network, 0) || *network < 1 {
		return Candidate{}, false
	}
	if info.EbsInfo == nil || info.EbsInfo.EbsOptimizedInfo == nil || info.EbsInfo.EbsOptimizedInfo.BaselineBandwidthInMbps == nil || *info.EbsInfo.EbsOptimizedInfo.BaselineBandwidthInMbps < 500 {
		return Candidate{}, false
	}
	return Candidate{name, cpu, mem, *network, *info.EbsInfo.EbsOptimizedInfo.BaselineBandwidthInMbps}, true
}

func contains[T comparable](items []T, target T) bool {
	for _, item := range items {
		if item == target {
			return true
		}
	}
	return false
}

func rankCandidates(infos []ec2types.InstanceTypeInfo) []Candidate {
	byName := map[string]Candidate{}
	for _, info := range infos {
		if c, ok := candidateFromInfo(info); ok {
			byName[c.InstanceType] = c
		}
	}
	result := make([]Candidate, 0, len(byName))
	for _, c := range byName {
		result = append(result, c)
	}
	preference := func(name string) int {
		for i, p := range Candidates {
			if name == p {
				return i
			}
		}
		return len(Candidates)
	}
	sort.Slice(result, func(i, j int) bool {
		a, b := result[i], result[j]
		if x, y := preference(a.InstanceType), preference(b.InstanceType); x != y {
			return x < y
		}
		if a.NetworkBaselineGbps != b.NetworkBaselineGbps {
			return a.NetworkBaselineGbps > b.NetworkBaselineGbps
		}
		if a.EBSBaselineMbps != b.EBSBaselineMbps {
			return a.EBSBaselineMbps > b.EBSBaselineMbps
		}
		if a.VCPUs != b.VCPUs {
			return a.VCPUs > b.VCPUs
		}
		abs := func(n int64) int64 {
			if n < 0 {
				return -n
			}
			return n
		}
		if x, y := abs(a.MemoryMiB-32768), abs(b.MemoryMiB-32768); x != y {
			return x < y
		}
		return a.InstanceType < b.InstanceType
	})
	return result
}

// IsPreferred reports whether a worker is in the established preferred list.
func IsPreferred(name string) bool {
	for _, candidate := range Candidates {
		if candidate == name {
			return true
		}
	}
	return false
}

// CPU-only instance, general-purpose and memory families use the Standard
// On-Demand quota. Other families require an explicit future policy.
func standardWorkerFamily(name string) bool {
	if len(name) < 2 || (name[0] != 'c' && name[0] != 'm' && name[0] != 'r') {
		return false
	}
	return name[1] >= '0' && name[1] <= '9'
}

// Note describes the proposed type and whether subnet-level availability is known.
func (d Discovery) Note() string {
	c := d.Candidate
	result := fmt.Sprintf("Model staging worker: %s (%d vCPUs, %g GiB memory, baseline network %g Gbps, EBS %d Mbps)", c.InstanceType, c.VCPUs, float64(c.MemoryMiB)/1024, c.NetworkBaselineGbps, c.EBSBaselineMbps)
	if !d.ZonesChecked {
		result += " (project subnet availability not yet checked)"
	}
	if !IsPreferred(c.InstanceType) {
		result += "; pricing is not checked; deploy requires --accept-staging-type " + c.InstanceType
	}
	return result
}
