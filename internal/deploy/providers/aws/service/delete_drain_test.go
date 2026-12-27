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

package service

import (
	"context"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/ec2"
	ec2types "github.com/aws/aws-sdk-go-v2/service/ec2/types"
)

type fakeENIDescribe struct {
	count int
}

func (f *fakeENIDescribe) DescribeNetworkInterfaces(context.Context, *ec2.DescribeNetworkInterfacesInput, ...func(*ec2.Options)) (*ec2.DescribeNetworkInterfacesOutput, error) {
	interfaces := make([]ec2types.NetworkInterface, f.count)
	for i := range interfaces {
		interfaces[i].NetworkInterfaceId = aws.String("eni-test")
	}
	return &ec2.DescribeNetworkInterfacesOutput{NetworkInterfaces: interfaces}, nil
}

func TestDescribeServiceDeleteDrain_WaitsForENIs(t *testing.T) {
	t.Parallel()

	snap, err := DescribeServiceDeleteDrain(
		context.Background(),
		&fakeASGDescribe{},
		&fakeENIDescribe{count: 1},
		"lvx-srv-x",
		"sg-abc",
	)
	if err != nil {
		t.Fatal(err)
	}
	if snap.Gone {
		t.Fatal("expected not gone while ENI attached")
	}
	if snap.Summary != "1 ENI still attached to security group" {
		t.Fatalf("summary=%q", snap.Summary)
	}
}

func TestDescribeServiceDeleteDrain_ReadyWhenENIsClear(t *testing.T) {
	t.Parallel()

	snap, err := DescribeServiceDeleteDrain(
		context.Background(),
		&fakeASGDescribe{},
		&fakeENIDescribe{count: 0},
		"lvx-srv-x",
		"sg-abc",
	)
	if err != nil {
		t.Fatal(err)
	}
	if !snap.Gone {
		t.Fatal("expected gone when ASG absent and no ENIs")
	}
}
