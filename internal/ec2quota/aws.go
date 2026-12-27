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
	"fmt"
	"strings"
	"sync"

	"lvx-deploy/internal/awsapierr"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/ec2"
	ec2types "github.com/aws/aws-sdk-go-v2/service/ec2/types"
	"github.com/aws/aws-sdk-go-v2/service/servicequotas"
)

// Report is the outcome of an AWS-backed On-Demand vCPU quota evaluation.
type Report struct {
	Families []FamilyResult
}

type serviceQuotasAPI interface {
	ListServiceQuotas(context.Context, *servicequotas.ListServiceQuotasInput, ...func(*servicequotas.Options)) (*servicequotas.ListServiceQuotasOutput, error)
	GetAWSDefaultServiceQuota(context.Context, *servicequotas.GetAWSDefaultServiceQuotaInput, ...func(*servicequotas.Options)) (*servicequotas.GetAWSDefaultServiceQuotaOutput, error)
}

type ec2QuotaAPI interface {
	DescribeInstances(context.Context, *ec2.DescribeInstancesInput, ...func(*ec2.Options)) (*ec2.DescribeInstancesOutput, error)
	DescribeInstanceTypes(context.Context, *ec2.DescribeInstanceTypesInput, ...func(*ec2.Options)) (*ec2.DescribeInstanceTypesOutput, error)
}

type awsReader struct {
	region string
	sq     serviceQuotasAPI
	ec2    ec2QuotaAPI
}

var trackedQuotas = []struct {
	code   string
	family Family
}{
	{quotaCodeGVT, FamilyGVT},
	{quotaCodeStandard, FamilyStandard},
	{quotaCodeP, FamilyP},
}

// Evaluate loads applied On-Demand vCPU quotas and regional usage from AWS, then runs demand checks.
func Evaluate(ctx context.Context, cfg aws.Config, in DemandInput) (Report, error) {
	region := strings.TrimSpace(in.Region)
	if region == "" {
		return Report{}, fmt.Errorf("ec2 quota check: region is required")
	}

	return newAWSReader(cfg, region).evaluate(ctx, in)
}

// evaluate loads applied quotas and running vCPU usage together, then compares them to demand.
func (r *awsReader) evaluate(ctx context.Context, in DemandInput) (Report, error) {
	applied, quotaIncomplete, usage, typeVCPU, err := r.loadQuotasAndUsage(ctx)
	if err != nil {
		return Report{}, err
	}

	demandIn := in
	if strings.TrimSpace(demandIn.Region) == "" {
		demandIn.Region = r.region
	}
	demandIn.UsageByFamily = usage
	demandIn.AppliedByFamily = applied
	demandIn.Lookup = chainLookup(in.Lookup, typeVCPU)

	results := EvaluateDemand(demandIn)
	for i := range results {
		if quotaIncomplete[results[i].Family] {
			results[i].Incomplete = true
			results[i].Short = false
		}
	}
	return Report{Families: results}, nil
}

// loadQuotasAndUsage fetches applied On-Demand vCPU quotas and running-instance usage at the same time.
// A quota error is returned ahead of a usage error.
func (r *awsReader) loadQuotasAndUsage(ctx context.Context) (map[Family]int, map[Family]bool, map[Family]int, map[string]int, error) {
	var (
		applied         map[Family]int
		quotaIncomplete map[Family]bool
		usage           map[Family]int
		typeVCPU        map[string]int
		quotaErr        error
		usageErr        error
		wg              sync.WaitGroup
	)
	wg.Add(2)
	go func() {
		defer wg.Done()
		applied, quotaIncomplete, quotaErr = r.appliedQuotas(ctx)
	}()
	go func() {
		defer wg.Done()
		usage, typeVCPU, usageErr = r.usageByFamily(ctx)
	}()
	wg.Wait()
	if quotaErr != nil {
		return nil, nil, nil, nil, quotaErr
	}
	if usageErr != nil {
		return nil, nil, nil, nil, usageErr
	}
	return applied, quotaIncomplete, usage, typeVCPU, nil
}

func newAWSReader(cfg aws.Config, region string) *awsReader {
	return &awsReader{
		region: region,
		sq: servicequotas.NewFromConfig(cfg, func(o *servicequotas.Options) {
			o.Region = region
		}),
		ec2: ec2.NewFromConfig(cfg, func(o *ec2.Options) {
			o.Region = region
		}),
	}
}

func (r *awsReader) appliedQuotas(ctx context.Context) (map[Family]int, map[Family]bool, error) {
	listed, err := r.listEC2QuotaValues(ctx)
	if err != nil {
		return nil, nil, err
	}

	applied := map[Family]int{}
	incomplete := map[Family]bool{}
	for _, q := range trackedQuotas {
		if value, ok := listed[q.code]; ok {
			applied[q.family] = quotaValueInt(value)
			continue
		}
		value, err := r.defaultQuotaValue(ctx, q.code)
		if err != nil {
			if quotaLookupNotFound(err) {
				incomplete[q.family] = true
				continue
			}
			return nil, nil, fmt.Errorf("get default service quota %s: %w", q.code, err)
		}
		applied[q.family] = value
	}
	return applied, incomplete, nil
}

func (r *awsReader) listEC2QuotaValues(ctx context.Context) (map[string]float64, error) {
	out := map[string]float64{}
	var token *string
	for {
		page, err := r.sq.ListServiceQuotas(ctx, &servicequotas.ListServiceQuotasInput{
			ServiceCode: aws.String("ec2"),
			NextToken:   token,
		})
		if err != nil {
			return nil, fmt.Errorf("list service quotas for ec2: %w", err)
		}
		for _, q := range page.Quotas {
			code := strings.TrimSpace(aws.ToString(q.QuotaCode))
			if code == "" {
				continue
			}
			if _, tracked := quotaFamily(code); tracked {
				out[code] = aws.ToFloat64(q.Value)
			}
		}
		if page.NextToken == nil || strings.TrimSpace(*page.NextToken) == "" {
			break
		}
		token = page.NextToken
	}
	return out, nil
}

func (r *awsReader) defaultQuotaValue(ctx context.Context, quotaCode string) (int, error) {
	out, err := r.sq.GetAWSDefaultServiceQuota(ctx, &servicequotas.GetAWSDefaultServiceQuotaInput{
		ServiceCode: aws.String("ec2"),
		QuotaCode:   aws.String(quotaCode),
	})
	if err != nil {
		return 0, err
	}
	if out.Quota == nil {
		return 0, fmt.Errorf("empty default quota for %s", quotaCode)
	}
	return quotaValueInt(aws.ToFloat64(out.Quota.Value)), nil
}

func quotaFamily(code string) (Family, bool) {
	switch code {
	case quotaCodeGVT:
		return FamilyGVT, true
	case quotaCodeStandard:
		return FamilyStandard, true
	case quotaCodeP:
		return FamilyP, true
	default:
		return 0, false
	}
}

func quotaValueInt(value float64) int {
	return int(value)
}

func quotaLookupNotFound(err error) bool {
	return awsapierr.NotFound(err) || awsapierr.HasCode(err, "NoSuchResourceException")
}

func (r *awsReader) usageByFamily(ctx context.Context) (map[Family]int, map[string]int, error) {
	typeCounts := map[string]int{}
	var token *string
	for {
		page, err := r.ec2.DescribeInstances(ctx, &ec2.DescribeInstancesInput{
			Filters: []ec2types.Filter{
				{
					Name:   aws.String("instance-state-name"),
					Values: []string{"pending", "running"},
				},
			},
			NextToken: token,
		})
		if err != nil {
			return nil, nil, fmt.Errorf("describe instances: %w", err)
		}
		for _, res := range page.Reservations {
			for _, inst := range res.Instances {
				t := string(inst.InstanceType)
				if t == "" {
					continue
				}
				typeCounts[strings.ToLower(t)]++
			}
		}
		if page.NextToken == nil || strings.TrimSpace(*page.NextToken) == "" {
			break
		}
		token = page.NextToken
	}

	typeVCPU, err := r.instanceTypeVCPUs(ctx, typeCounts)
	if err != nil {
		return nil, nil, err
	}

	usage := map[Family]int{}
	for instanceType, count := range typeCounts {
		vcpu, ok := typeVCPU[instanceType]
		if !ok || vcpu <= 0 {
			continue
		}
		family, ok := FamilyFromInstanceType(instanceType)
		if !ok {
			continue
		}
		usage[family] += count * vcpu
	}
	return usage, typeVCPU, nil
}

func (r *awsReader) instanceTypeVCPUs(ctx context.Context, typeCounts map[string]int) (map[string]int, error) {
	if len(typeCounts) == 0 {
		return map[string]int{}, nil
	}
	types := make([]ec2types.InstanceType, 0, len(typeCounts))
	for t := range typeCounts {
		types = append(types, ec2types.InstanceType(t))
	}

	out := map[string]int{}
	var token *string
	for {
		page, err := r.ec2.DescribeInstanceTypes(ctx, &ec2.DescribeInstanceTypesInput{
			InstanceTypes: types,
			NextToken:     token,
		})
		if err != nil {
			return nil, fmt.Errorf("describe instance types: %w", err)
		}
		for _, info := range page.InstanceTypes {
			key := strings.ToLower(string(info.InstanceType))
			if info.VCpuInfo == nil || info.VCpuInfo.DefaultVCpus == nil {
				continue
			}
			out[key] = int(aws.ToInt32(info.VCpuInfo.DefaultVCpus))
		}
		if page.NextToken == nil || strings.TrimSpace(*page.NextToken) == "" {
			break
		}
		token = page.NextToken
	}
	return out, nil
}

func chainLookup(planLookup InstanceVCPULookup, awsTypes map[string]int) InstanceVCPULookup {
	return func(instanceType string) (int, bool) {
		if planLookup != nil {
			if v, ok := planLookup(instanceType); ok {
				return v, true
			}
		}
		key := strings.ToLower(strings.TrimSpace(instanceType))
		v, ok := awsTypes[key]
		return v, ok
	}
}
