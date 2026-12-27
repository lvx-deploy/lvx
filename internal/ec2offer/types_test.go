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
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/ec2"
	ec2types "github.com/aws/aws-sdk-go-v2/service/ec2/types"
)

type fakeOfferings struct {
	pages []ec2.DescribeInstanceTypeOfferingsOutput
	calls int
	check func(*ec2.DescribeInstanceTypeOfferingsInput) error
}

func (f *fakeOfferings) DescribeInstanceTypeOfferings(_ context.Context, in *ec2.DescribeInstanceTypeOfferingsInput, _ ...func(*ec2.Options)) (*ec2.DescribeInstanceTypeOfferingsOutput, error) {
	if f.calls >= len(f.pages) {
		return nil, errors.New("unexpected page")
	}
	page := f.pages[f.calls]
	f.calls++
	if f.check != nil {
		if err := f.check(in); err != nil {
			return nil, err
		}
		return &page, nil
	}
	if in.LocationType != ec2types.LocationTypeRegion {
		return nil, errors.New("location type")
	}
	return &page, nil
}

func TestInstanceTypesPaginates(t *testing.T) {
	api := &fakeOfferings{pages: []ec2.DescribeInstanceTypeOfferingsOutput{
		{
			InstanceTypeOfferings: []ec2types.InstanceTypeOffering{{InstanceType: ec2types.InstanceTypeG6Xlarge}},
			NextToken:             aws.String("next"),
		},
		{
			InstanceTypeOfferings: []ec2types.InstanceTypeOffering{{InstanceType: ec2types.InstanceTypeG4dnXlarge}},
		},
	}}

	got, err := instanceTypes(context.Background(), api, "us-west-1")
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := got["g6.xlarge"]; !ok {
		t.Fatalf("types = %#v", got)
	}
	if _, ok := got["g4dn.xlarge"]; !ok {
		t.Fatalf("types = %#v", got)
	}
	if api.calls != 2 {
		t.Fatalf("calls = %d", api.calls)
	}
}

func TestInstanceTypesRequiresRegion(t *testing.T) {
	if _, err := instanceTypes(context.Background(), &fakeOfferings{}, "  "); err == nil {
		t.Fatal("expected region error")
	}
}

func TestZonesReadsAvailabilityZones(t *testing.T) {
	az := "us-west-2b"
	api := &fakeOfferings{pages: []ec2.DescribeInstanceTypeOfferingsOutput{
		{
			InstanceTypeOfferings: []ec2types.InstanceTypeOffering{{
				InstanceType: ec2types.InstanceTypeG6Xlarge,
				Location:     aws.String(az),
			}},
		},
	}}
	api.check = func(in *ec2.DescribeInstanceTypeOfferingsInput) error {
		if in.LocationType != ec2types.LocationTypeAvailabilityZone {
			return errors.New("location type")
		}
		if len(in.Filters) != 1 || aws.ToString(in.Filters[0].Name) != "instance-type" || len(in.Filters[0].Values) != 1 || in.Filters[0].Values[0] != "g6.xlarge" {
			return errors.New("filter")
		}
		return nil
	}

	got, err := zones(context.Background(), api, "us-west-2", "g6.xlarge")
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0] != az {
		t.Fatalf("zones = %#v", got)
	}
}
