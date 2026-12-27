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
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/ec2"
	ec2types "github.com/aws/aws-sdk-go-v2/service/ec2/types"
)

func workerInfo(name string, net float64, ebs int32) ec2types.InstanceTypeInfo {
	return ec2types.InstanceTypeInfo{
		InstanceType: ec2types.InstanceType(name), BareMetal: aws.Bool(false), BurstablePerformanceSupported: aws.Bool(false),
		ProcessorInfo:         &ec2types.ProcessorInfo{SupportedArchitectures: []ec2types.ArchitectureType{ec2types.ArchitectureTypeX8664}},
		SupportedUsageClasses: []ec2types.UsageClassType{ec2types.UsageClassTypeOnDemand}, SupportedRootDeviceTypes: []ec2types.RootDeviceType{ec2types.RootDeviceTypeEbs}, SupportedVirtualizationTypes: []ec2types.VirtualizationType{ec2types.VirtualizationTypeHvm},
		VCpuInfo: &ec2types.VCpuInfo{DefaultVCpus: aws.Int32(16)}, MemoryInfo: &ec2types.MemoryInfo{SizeInMiB: aws.Int64(32768)},
		NetworkInfo: &ec2types.NetworkInfo{EnaSupport: ec2types.EnaSupportRequired, DefaultNetworkCardIndex: aws.Int32(0), NetworkCards: []ec2types.NetworkCardInfo{{NetworkCardIndex: aws.Int32(0), BaselineBandwidthInGbps: aws.Float64(net)}}},
		EbsInfo:     &ec2types.EbsInfo{EbsOptimizedInfo: &ec2types.EbsOptimizedInfo{BaselineBandwidthInMbps: aws.Int32(ebs)}},
	}
}

func TestCandidateRequirements(t *testing.T) {
	tests := []struct {
		name   string
		mutate func(*ec2types.InstanceTypeInfo)
	}{
		{"gpu", func(i *ec2types.InstanceTypeInfo) { i.GpuInfo = &ec2types.GpuInfo{} }},
		{"inference accelerator", func(i *ec2types.InstanceTypeInfo) { i.InferenceAcceleratorInfo = &ec2types.InferenceAcceleratorInfo{} }},
		{"bare metal", func(i *ec2types.InstanceTypeInfo) { i.BareMetal = aws.Bool(true) }},
		{"unknown burstable", func(i *ec2types.InstanceTypeInfo) { i.BurstablePerformanceSupported = nil }},
		{"burstable", func(i *ec2types.InstanceTypeInfo) { i.BurstablePerformanceSupported = aws.Bool(true) }},
		{"wrong architecture", func(i *ec2types.InstanceTypeInfo) {
			i.ProcessorInfo.SupportedArchitectures = []ec2types.ArchitectureType{ec2types.ArchitectureTypeArm64}
		}},
		{"missing on demand", func(i *ec2types.InstanceTypeInfo) { i.SupportedUsageClasses = nil }},
		{"missing ebs boot", func(i *ec2types.InstanceTypeInfo) { i.SupportedRootDeviceTypes = nil }},
		{"missing hvm", func(i *ec2types.InstanceTypeInfo) { i.SupportedVirtualizationTypes = nil }},
		{"too many vcpus", func(i *ec2types.InstanceTypeInfo) { i.VCpuInfo.DefaultVCpus = aws.Int32(32) }},
		{"too little memory", func(i *ec2types.InstanceTypeInfo) { i.MemoryInfo.SizeInMiB = aws.Int64(8192) }},
		{"unknown network", func(i *ec2types.InstanceTypeInfo) { i.NetworkInfo.NetworkCards[0].BaselineBandwidthInGbps = nil }},
		{"slow network", func(i *ec2types.InstanceTypeInfo) {
			i.NetworkInfo.NetworkCards[0].BaselineBandwidthInGbps = aws.Float64(0.5)
		}},
		{"unknown ebs", func(i *ec2types.InstanceTypeInfo) { i.EbsInfo.EbsOptimizedInfo.BaselineBandwidthInMbps = nil }},
		{"slow ebs", func(i *ec2types.InstanceTypeInfo) {
			i.EbsInfo.EbsOptimizedInfo.BaselineBandwidthInMbps = aws.Int32(100)
		}},
	}
	if _, ok := candidateFromInfo(workerInfo("c7i.4xlarge", 5, 2000)); !ok {
		t.Fatal("valid type rejected")
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			info := workerInfo("c7i.4xlarge", 5, 2000)
			tt.mutate(&info)
			if _, ok := candidateFromInfo(info); ok {
				t.Fatal("unsafe or unknown instance accepted")
			}
		})
	}
}

func TestRankCandidates(t *testing.T) {
	infos := []ec2types.InstanceTypeInfo{workerInfo("m7i.4xlarge", 7, 3000), workerInfo("c6in.4xlarge", 2, 1000), workerInfo("c7i.4xlarge", 4, 2000), workerInfo("m6i.4xlarge", 7, 4000), workerInfo("c6i.4xlarge", 7, 4000)}
	got := rankCandidates(infos)
	want := []string{"c6in.4xlarge", "c7i.4xlarge", "c6i.4xlarge", "m6i.4xlarge", "m7i.4xlarge"}
	if len(got) != len(want) {
		t.Fatalf("got %+v", got)
	}
	for n := range want {
		if got[n].InstanceType != want[n] {
			t.Fatalf("ranked %+v", got)
		}
	}
}

type fakeDiscovery struct {
	offerings            []ec2.DescribeInstanceTypeOfferingsOutput
	types                []ec2types.InstanceTypeInfo
	expectedLocationType ec2types.LocationType
	expectedLocation     string
	calls                int
	err                  error
}

func (f *fakeDiscovery) DescribeInstanceTypeOfferings(_ context.Context, in *ec2.DescribeInstanceTypeOfferingsInput, _ ...func(*ec2.Options)) (*ec2.DescribeInstanceTypeOfferingsOutput, error) {
	if f.err != nil {
		return nil, f.err
	}
	if in.LocationType != f.expectedLocationType || len(in.Filters) != 1 || len(in.Filters[0].Values) != 1 || in.Filters[0].Values[0] != f.expectedLocation {
		return nil, fmt.Errorf("bad offerings query: %+v", in)
	}
	index := f.calls
	f.calls++
	if index >= len(f.offerings) {
		return nil, errors.New("unexpected page")
	}
	return &f.offerings[index], nil
}
func (f *fakeDiscovery) DescribeInstanceTypes(_ context.Context, in *ec2.DescribeInstanceTypesInput, _ ...func(*ec2.Options)) (*ec2.DescribeInstanceTypesOutput, error) {
	if len(in.InstanceTypes) > 100 {
		return nil, errors.New("batch too large")
	}
	return &ec2.DescribeInstanceTypesOutput{InstanceTypes: f.types}, nil
}
func TestDiscoverUsesZonesAndPaginates(t *testing.T) {
	f := &fakeDiscovery{expectedLocationType: ec2types.LocationTypeAvailabilityZone, expectedLocation: "us-west-2a", types: []ec2types.InstanceTypeInfo{workerInfo("c6i.4xlarge", 5, 2000), workerInfo("m6i.4xlarge", 8, 3000)}, offerings: []ec2.DescribeInstanceTypeOfferingsOutput{
		{InstanceTypeOfferings: []ec2types.InstanceTypeOffering{{InstanceType: "c6i.4xlarge", Location: aws.String("us-west-2a")}, {InstanceType: "m6i.4xlarge", Location: aws.String("us-west-2b")}}, NextToken: aws.String("next")},
		{InstanceTypeOfferings: []ec2types.InstanceTypeOffering{{InstanceType: "c6i.4xlarge", Location: aws.String("us-west-2a")}}},
	}}
	got, err := discover(context.Background(), f, "us-west-2", []string{"us-west-2a"})
	if err != nil || got.Candidate.InstanceType != "c6i.4xlarge" || !got.ZonesChecked || f.calls != 2 {
		t.Fatalf("got %+v %v, calls %d", got, err, f.calls)
	}
}
func TestDiscoverRegionNoCandidateAndLookupError(t *testing.T) {
	f := &fakeDiscovery{expectedLocationType: ec2types.LocationTypeRegion, expectedLocation: "us-west-2", offerings: []ec2.DescribeInstanceTypeOfferingsOutput{{}}}
	_, err := discover(context.Background(), f, "us-west-2", nil)
	if err == nil || !strings.Contains(err.Error(), "no suitable") {
		t.Fatalf("error %v", err)
	}
	f.err = errors.New("denied")
	_, err = discover(context.Background(), f, "us-west-2", nil)
	if err == nil || !strings.Contains(err.Error(), "denied") {
		t.Fatalf("error %v", err)
	}
}

type batchDiscovery struct {
	requests int
}

func (*batchDiscovery) DescribeInstanceTypeOfferings(context.Context, *ec2.DescribeInstanceTypeOfferingsInput, ...func(*ec2.Options)) (*ec2.DescribeInstanceTypeOfferingsOutput, error) {
	return nil, errors.New("unexpected call")
}
func (f *batchDiscovery) DescribeInstanceTypes(_ context.Context, in *ec2.DescribeInstanceTypesInput, _ ...func(*ec2.Options)) (*ec2.DescribeInstanceTypesOutput, error) {
	f.requests++
	if len(in.InstanceTypes) > 100 {
		return nil, errors.New("too many types")
	}
	if len(in.InstanceTypes) == 100 && in.NextToken == nil {
		return &ec2.DescribeInstanceTypesOutput{InstanceTypes: []ec2types.InstanceTypeInfo{workerInfo(string(in.InstanceTypes[0]), 1, 500)}, NextToken: aws.String("next")}, nil
	}
	return &ec2.DescribeInstanceTypesOutput{InstanceTypes: []ec2types.InstanceTypeInfo{workerInfo(string(in.InstanceTypes[len(in.InstanceTypes)-1]), 1, 500)}}, nil
}
func TestDescribeCandidatesBatchesAndPaginates(t *testing.T) {
	ids := make([]string, 101)
	for i := range ids {
		ids[i] = fmt.Sprintf("c%d.4xlarge", i)
	}
	f := &batchDiscovery{}
	got, err := describeCandidates(context.Background(), f, ids)
	if err != nil || f.requests != 3 || len(got) != 3 {
		t.Fatalf("infos %d, requests %d, error %v", len(got), f.requests, err)
	}
}

func TestDiscoverRegionalFallbackExplainsChoice(t *testing.T) {
	f := &fakeDiscovery{
		expectedLocationType: ec2types.LocationTypeRegion, expectedLocation: "us-east-1",
		offerings: []ec2.DescribeInstanceTypeOfferingsOutput{{InstanceTypeOfferings: []ec2types.InstanceTypeOffering{{InstanceType: "c6i.4xlarge", Location: aws.String("us-east-1")}}}},
		types:     []ec2types.InstanceTypeInfo{workerInfo("c6i.4xlarge", 5, 2000)},
	}
	got, err := discover(context.Background(), f, "us-east-1", nil)
	if err != nil || got.ZonesChecked || got.Candidate.InstanceType != "c6i.4xlarge" || !strings.Contains(got.Reason, "highest-ranked") {
		t.Fatalf("selection %+v, error %v", got, err)
	}
}

func TestDiscoverPrefersKnownTypeAndDisplaysUncertainty(t *testing.T) {
	f := &fakeDiscovery{
		expectedLocationType: ec2types.LocationTypeRegion, expectedLocation: "us-east-1",
		offerings: []ec2.DescribeInstanceTypeOfferingsOutput{{InstanceTypeOfferings: []ec2types.InstanceTypeOffering{
			{InstanceType: "c6in.4xlarge", Location: aws.String("us-east-1")},
			{InstanceType: "c6i.4xlarge", Location: aws.String("us-east-1")},
		}}},
		types: []ec2types.InstanceTypeInfo{workerInfo("c6in.4xlarge", 5, 2000), workerInfo("c6i.4xlarge", 10, 4000)},
	}
	got, err := discover(context.Background(), f, "us-east-1", nil)
	if err != nil || got.Candidate.InstanceType != "c6in.4xlarge" || got.ZonesChecked || !strings.Contains(got.Note(), "subnet availability not yet checked") {
		t.Fatalf("selection %+v, error %v", got, err)
	}
	if strings.Contains(got.Note(), "--accept-staging-type") {
		t.Fatalf("preferred type needs no explicit acceptance: %s", got.Note())
	}
}

func TestAlternativeNoteExplainsAcceptance(t *testing.T) {
	d := Discovery{Candidate: Candidate{InstanceType: "c6i.2xlarge", VCPUs: 8, MemoryMiB: 16384, NetworkBaselineGbps: 2, EBSBaselineMbps: 1000}, ZonesChecked: true}
	for _, want := range []string{"8 vCPUs", "16 GiB", "2 Gbps", "1000 Mbps", "pricing is not checked", "--accept-staging-type c6i.2xlarge"} {
		if !strings.Contains(d.Note(), want) {
			t.Fatalf("missing %q from %q", want, d.Note())
		}
	}
}
