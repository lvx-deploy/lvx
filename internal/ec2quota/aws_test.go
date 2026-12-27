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

package ec2quota

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/ec2"
	ec2types "github.com/aws/aws-sdk-go-v2/service/ec2/types"
	"github.com/aws/aws-sdk-go-v2/service/servicequotas"
	sqtypes "github.com/aws/aws-sdk-go-v2/service/servicequotas/types"
	"github.com/aws/smithy-go"

	plantypes "lvx-deploy/internal/types/plan"
)

type fakeServiceQuotas struct {
	listPages [][]sqtypes.ServiceQuota
	listIndex int
	defaults  map[string]float64
	defaultFn func(code string) (*servicequotas.GetAWSDefaultServiceQuotaOutput, error)
}

func (f *fakeServiceQuotas) ListServiceQuotas(_ context.Context, in *servicequotas.ListServiceQuotasInput, _ ...func(*servicequotas.Options)) (*servicequotas.ListServiceQuotasOutput, error) {
	if f.listIndex >= len(f.listPages) {
		return &servicequotas.ListServiceQuotasOutput{}, nil
	}
	page := f.listPages[f.listIndex]
	f.listIndex++
	out := &servicequotas.ListServiceQuotasOutput{Quotas: page}
	if f.listIndex < len(f.listPages) {
		out.NextToken = aws.String("more")
	}
	_ = in
	return out, nil
}

func (f *fakeServiceQuotas) GetAWSDefaultServiceQuota(_ context.Context, in *servicequotas.GetAWSDefaultServiceQuotaInput, _ ...func(*servicequotas.Options)) (*servicequotas.GetAWSDefaultServiceQuotaOutput, error) {
	if f.defaultFn != nil {
		return f.defaultFn(aws.ToString(in.QuotaCode))
	}
	value, ok := f.defaults[aws.ToString(in.QuotaCode)]
	if !ok {
		return nil, &smithy.GenericAPIError{Code: "NoSuchResourceException", Message: "not found"}
	}
	return &servicequotas.GetAWSDefaultServiceQuotaOutput{
		Quota: &sqtypes.ServiceQuota{QuotaCode: in.QuotaCode, Value: aws.Float64(value)},
	}, nil
}

type fakeEC2Quota struct {
	instancePages [][]ec2types.Instance
	instanceIndex int
	typeVCPU      map[string]int32
	typePages     [][]ec2types.InstanceTypeInfo
	typeIndex     int
}

func (f *fakeEC2Quota) DescribeInstances(_ context.Context, in *ec2.DescribeInstancesInput, _ ...func(*ec2.Options)) (*ec2.DescribeInstancesOutput, error) {
	if f.instanceIndex >= len(f.instancePages) {
		return &ec2.DescribeInstancesOutput{}, nil
	}
	page := f.instancePages[f.instanceIndex]
	f.instanceIndex++
	res := []ec2types.Reservation{{Instances: page}}
	out := &ec2.DescribeInstancesOutput{Reservations: res}
	if f.instanceIndex < len(f.instancePages) {
		out.NextToken = aws.String("more")
	}
	_ = in
	return out, nil
}

func (f *fakeEC2Quota) DescribeInstanceTypes(_ context.Context, in *ec2.DescribeInstanceTypesInput, _ ...func(*ec2.Options)) (*ec2.DescribeInstanceTypesOutput, error) {
	if len(f.typePages) > 0 {
		if f.typeIndex >= len(f.typePages) {
			return &ec2.DescribeInstanceTypesOutput{}, nil
		}
		page := f.typePages[f.typeIndex]
		f.typeIndex++
		out := &ec2.DescribeInstanceTypesOutput{InstanceTypes: page}
		if f.typeIndex < len(f.typePages) {
			out.NextToken = aws.String("more")
		}
		return out, nil
	}
	var infos []ec2types.InstanceTypeInfo
	for _, t := range in.InstanceTypes {
		key := string(t)
		v, ok := f.typeVCPU[key]
		if !ok {
			continue
		}
		infos = append(infos, ec2types.InstanceTypeInfo{
			InstanceType: t,
			VCpuInfo:     &ec2types.VCpuInfo{DefaultVCpus: aws.Int32(v)},
		})
	}
	return &ec2.DescribeInstanceTypesOutput{InstanceTypes: infos}, nil
}

func TestEvaluateAWS_listReturnsGVTZero(t *testing.T) {
	t.Parallel()

	reader := &awsReader{
		region: "us-west-2",
		sq: &fakeServiceQuotas{
			listPages: [][]sqtypes.ServiceQuota{
				{{QuotaCode: aws.String(quotaCodeGVT), Value: aws.Float64(0)}},
			},
			defaults: map[string]float64{quotaCodeStandard: 5, quotaCodeP: 0},
		},
		ec2: &fakeEC2Quota{},
	}
	applied, incomplete, err := reader.appliedQuotas(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if incomplete[FamilyGVT] || applied[FamilyGVT] != 0 {
		t.Fatalf("applied=%v incomplete=%v", applied, incomplete)
	}
	if applied[FamilyStandard] != 5 || applied[FamilyP] != 0 {
		t.Fatalf("expected default fallback for other families, applied=%v", applied)
	}

	fresh := &awsReader{
		region: "us-west-2",
		sq: &fakeServiceQuotas{
			listPages: [][]sqtypes.ServiceQuota{
				{{QuotaCode: aws.String(quotaCodeGVT), Value: aws.Float64(0)}},
			},
			defaults: map[string]float64{quotaCodeStandard: 5, quotaCodeP: 0},
		},
		ec2: &fakeEC2Quota{},
	}
	in := DemandInput{
		Region: "us-west-2",
		ImagesToBuild: []plantypes.Image{
			g4dnImage("img-a"),
			g4dnImage("img-b"),
			g4dnImage("img-c"),
		},
	}
	report, err := fresh.evaluate(context.Background(), in)
	if err != nil {
		t.Fatal(err)
	}
	gvt := resultForFamily(t, report.Families, FamilyGVT)
	if gvt == nil || !gvt.Short || gvt.Applied != 0 || gvt.Needed != 12 {
		t.Fatalf("GVT = %+v", gvt)
	}
}

func TestEvaluateAWS_defaultQuotaWhenMissingFromList(t *testing.T) {
	t.Parallel()

	reader := &awsReader{
		region: "us-west-2",
		sq: &fakeServiceQuotas{
			listPages: [][]sqtypes.ServiceQuota{{}},
			defaults:  map[string]float64{quotaCodeGVT: 0, quotaCodeStandard: 5, quotaCodeP: 0},
		},
		ec2: &fakeEC2Quota{},
	}
	applied, incomplete, err := reader.appliedQuotas(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if incomplete[FamilyGVT] || applied[FamilyGVT] != 0 {
		t.Fatalf("applied=%v incomplete=%v", applied, incomplete)
	}
}

func TestEvaluateAWS_quotaNotFoundMarksIncomplete(t *testing.T) {
	t.Parallel()

	reader := &awsReader{
		region: "us-west-2",
		sq: &fakeServiceQuotas{
			listPages: [][]sqtypes.ServiceQuota{{}},
			defaultFn: func(string) (*servicequotas.GetAWSDefaultServiceQuotaOutput, error) {
				return nil, &smithy.GenericAPIError{Code: "NoSuchResourceException", Message: "missing"}
			},
		},
		ec2: &fakeEC2Quota{},
	}
	_, incomplete, err := reader.appliedQuotas(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if !incomplete[FamilyGVT] || !incomplete[FamilyStandard] || !incomplete[FamilyP] {
		t.Fatalf("incomplete=%v", incomplete)
	}

	in := DemandInput{
		Region:        "us-west-2",
		ImagesToBuild: []plantypes.Image{g4dnImage("img-a")},
	}
	report, err := reader.evaluate(context.Background(), in)
	if err != nil {
		t.Fatal(err)
	}
	gvt := resultForFamily(t, report.Families, FamilyGVT)
	if gvt == nil || !gvt.Incomplete || gvt.Short {
		t.Fatalf("GVT = %+v", gvt)
	}
}

func TestEvaluateAWS_usageCountsRunningNotStopped(t *testing.T) {
	t.Parallel()

	reader := &awsReader{
		region: "us-west-2",
		sq: &fakeServiceQuotas{
			listPages: [][]sqtypes.ServiceQuota{{{QuotaCode: aws.String(quotaCodeGVT), Value: aws.Float64(8)}}},
			defaults:  map[string]float64{quotaCodeStandard: 5, quotaCodeP: 0},
		},
		ec2: &fakeEC2Quota{
			instancePages: [][]ec2types.Instance{{
				{InstanceType: ec2types.InstanceTypeG4dnXlarge},
			}},
			typeVCPU: map[string]int32{"g4dn.xlarge": 4},
		},
	}
	usage, _, err := reader.usageByFamily(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if usage[FamilyGVT] != 4 {
		t.Fatalf("usage = %d, want 4", usage[FamilyGVT])
	}
}

func TestEvaluateAWS_describeInstancesPagination(t *testing.T) {
	t.Parallel()

	reader := &awsReader{
		region: "us-west-2",
		ec2: &fakeEC2Quota{
			instancePages: [][]ec2types.Instance{
				{{InstanceType: ec2types.InstanceTypeG4dnXlarge}},
				{{InstanceType: ec2types.InstanceTypeG4dnXlarge}},
			},
			typeVCPU: map[string]int32{"g4dn.xlarge": 4},
		},
	}
	usage, _, err := reader.usageByFamily(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if usage[FamilyGVT] != 8 {
		t.Fatalf("usage = %d, want 8", usage[FamilyGVT])
	}
}

func TestEvaluateAWS_missingVCpuInfoDoesNotPanic(t *testing.T) {
	t.Parallel()

	reader := &awsReader{
		region: "us-west-2",
		ec2: &fakeEC2Quota{
			instancePages: [][]ec2types.Instance{{
				{InstanceType: ec2types.InstanceTypeG4dnXlarge},
			}},
			typePages: [][]ec2types.InstanceTypeInfo{{
				{InstanceType: ec2types.InstanceTypeG4dnXlarge, VCpuInfo: nil},
			}},
		},
	}
	usage, typeVCPU, err := reader.usageByFamily(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(typeVCPU) != 0 || usage[FamilyGVT] != 0 {
		t.Fatalf("usage=%v typeVCPU=%v", usage, typeVCPU)
	}
}

func TestEvaluateAWS_accessDeniedReturnsError(t *testing.T) {
	t.Parallel()

	reader := &awsReader{
		region: "us-west-2",
		sq: &fakeServiceQuotasErr{
			err: &smithy.GenericAPIError{Code: "AccessDenied", Message: "denied"},
		},
		ec2: &fakeEC2Quota{},
	}
	_, _, err := reader.appliedQuotas(context.Background())
	if err == nil || !containsAccessDenied(err) {
		t.Fatalf("err = %v", err)
	}
}

type fakeServiceQuotasErr struct {
	err error
}

func (f *fakeServiceQuotasErr) ListServiceQuotas(context.Context, *servicequotas.ListServiceQuotasInput, ...func(*servicequotas.Options)) (*servicequotas.ListServiceQuotasOutput, error) {
	return nil, f.err
}

func (f *fakeServiceQuotasErr) GetAWSDefaultServiceQuota(context.Context, *servicequotas.GetAWSDefaultServiceQuotaInput, ...func(*servicequotas.Options)) (*servicequotas.GetAWSDefaultServiceQuotaOutput, error) {
	return nil, f.err
}

func containsAccessDenied(err error) bool {
	var api smithy.APIError
	return errors.As(err, &api) && api.ErrorCode() == "AccessDenied"
}

func TestLoadQuotasAndUsageOverlap(t *testing.T) {
	quotaEntered := make(chan struct{})
	usageEntered := make(chan struct{})
	release := make(chan struct{})
	reader := &awsReader{
		region: "us-west-1",
		sq:     &blockingQuotas{entered: quotaEntered, release: release},
		ec2:    &blockingEC2{entered: usageEntered, release: release},
	}
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
	defer cancel()

	done := make(chan error, 1)
	go func() {
		_, err := reader.evaluate(ctx, DemandInput{Region: "us-west-1"})
		done <- err
	}()
	for _, entered := range []<-chan struct{}{quotaEntered, usageEntered} {
		select {
		case <-entered:
		case <-ctx.Done():
			t.Fatal("quota and usage reads did not overlap")
		}
	}
	close(release)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

func TestLoadQuotasAndUsagePrefersQuotaError(t *testing.T) {
	reader := &awsReader{
		region: "us-west-1",
		sq:     &fakeServiceQuotasErr{err: &smithy.GenericAPIError{Code: "AccessDenied", Message: "quota down"}},
		ec2:    errEC2Quota{err: &smithy.GenericAPIError{Code: "AccessDenied", Message: "usage down"}},
	}
	_, err := reader.evaluate(context.Background(), DemandInput{Region: "us-west-1"})
	if err == nil || !strings.Contains(err.Error(), "list service quotas") {
		t.Fatalf("err = %v", err)
	}
}

type blockingQuotas struct {
	entered chan struct{}
	release <-chan struct{}
}

func (b *blockingQuotas) ListServiceQuotas(ctx context.Context, _ *servicequotas.ListServiceQuotasInput, _ ...func(*servicequotas.Options)) (*servicequotas.ListServiceQuotasOutput, error) {
	close(b.entered)
	select {
	case <-b.release:
		return &servicequotas.ListServiceQuotasOutput{}, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func (b *blockingQuotas) GetAWSDefaultServiceQuota(_ context.Context, in *servicequotas.GetAWSDefaultServiceQuotaInput, _ ...func(*servicequotas.Options)) (*servicequotas.GetAWSDefaultServiceQuotaOutput, error) {
	return nil, &smithy.GenericAPIError{Code: "NoSuchResourceException", Message: "missing " + aws.ToString(in.QuotaCode)}
}

type blockingEC2 struct {
	entered chan struct{}
	release <-chan struct{}
}

func (b *blockingEC2) DescribeInstances(ctx context.Context, _ *ec2.DescribeInstancesInput, _ ...func(*ec2.Options)) (*ec2.DescribeInstancesOutput, error) {
	close(b.entered)
	select {
	case <-b.release:
		return &ec2.DescribeInstancesOutput{}, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func (b *blockingEC2) DescribeInstanceTypes(context.Context, *ec2.DescribeInstanceTypesInput, ...func(*ec2.Options)) (*ec2.DescribeInstanceTypesOutput, error) {
	return &ec2.DescribeInstanceTypesOutput{}, nil
}

type errEC2Quota struct{ err error }

func (f errEC2Quota) DescribeInstances(context.Context, *ec2.DescribeInstancesInput, ...func(*ec2.Options)) (*ec2.DescribeInstancesOutput, error) {
	return nil, f.err
}

func (f errEC2Quota) DescribeInstanceTypes(context.Context, *ec2.DescribeInstanceTypesInput, ...func(*ec2.Options)) (*ec2.DescribeInstanceTypesOutput, error) {
	return nil, f.err
}
