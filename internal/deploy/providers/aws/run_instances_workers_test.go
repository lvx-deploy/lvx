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

package aws

import (
	"context"
	"errors"
	"lvx-deploy/internal/deploy/deployment"
	"net/http"
	"strings"
	"testing"

	awssdk "github.com/aws/aws-sdk-go-v2/aws"
	awshttp "github.com/aws/aws-sdk-go-v2/aws/transport/http"
	"github.com/aws/aws-sdk-go-v2/service/ec2"
	ec2types "github.com/aws/aws-sdk-go-v2/service/ec2/types"
	smithy "github.com/aws/smithy-go"
	smithyhttp "github.com/aws/smithy-go/transport/http"

	"lvx-deploy/internal/ec2offer"
)

type fakeRunInstancesClient struct {
	calls    []string
	failures map[string]error
}

func (f *fakeRunInstancesClient) RunInstances(_ context.Context, params *ec2.RunInstancesInput, _ ...func(*ec2.Options)) (*ec2.RunInstancesOutput, error) {
	subnet := awssdk.ToString(params.SubnetId)
	f.calls = append(f.calls, subnet)
	if err, ok := f.failures[subnet]; ok {
		return nil, err
	}
	return &ec2.RunInstancesOutput{
		Instances: []ec2types.Instance{
			{InstanceId: awssdk.String("i-success")},
		},
	}, nil
}

func capacityError() error {
	return &smithy.GenericAPIError{Code: "InsufficientInstanceCapacity", Message: "no capacity"}
}

func TestRunWorkerInstances_FailoverSubnet(t *testing.T) {
	client := &fakeRunInstancesClient{
		failures: map[string]error{
			"subnet-a": capacityError(),
		},
	}
	input := &ec2.RunInstancesInput{}
	id, subnet, failover, err := runWorkerInstances(context.Background(), client, input, []string{"subnet-a", "subnet-b"}, workerOfferingCheck{})
	if failover != deployment.WorkerLaunchFailoverCapacity {
		t.Fatalf("failover = %q", failover)
	}
	if err != nil {
		t.Fatalf("runWorkerInstances: %v", err)
	}
	if id != "i-success" || subnet != "subnet-b" {
		t.Fatalf("got id=%q subnet=%q, want i-success subnet-b", id, subnet)
	}
	if len(client.calls) != 2 || client.calls[0] != "subnet-a" || client.calls[1] != "subnet-b" {
		t.Fatalf("calls = %v, want [subnet-a subnet-b]", client.calls)
	}
}

func TestRunWorkerInstances_AllSubnetsCapacity(t *testing.T) {
	client := &fakeRunInstancesClient{
		failures: map[string]error{
			"subnet-a": capacityError(),
			"subnet-b": capacityError(),
		},
	}
	_, _, _, err := runWorkerInstances(context.Background(), client, &ec2.RunInstancesInput{}, []string{"subnet-a", "subnet-b"}, workerOfferingCheck{})
	if err == nil {
		t.Fatal("expected error")
	}
	if !strings.Contains(err.Error(), "insufficient instance capacity") {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestOrderSubnetCandidatesPrimaryFirst(t *testing.T) {
	got := orderSubnetCandidatesPrimaryFirst("subnet-b", []string{"subnet-a", "subnet-b", "subnet-c"})
	want := []string{"subnet-b", "subnet-a", "subnet-c"}
	if len(got) != len(want) {
		t.Fatalf("got %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("got %v, want %v", got, want)
		}
	}
}

func TestRunWorkerInstances_UnsupportedNotInRegion(t *testing.T) {
	client := &fakeRunInstancesClient{failures: map[string]error{
		"subnet-a": unsupportedError("req-1"),
		"subnet-b": unsupportedError("req-1"),
	}}
	input := &ec2.RunInstancesInput{InstanceType: ec2types.InstanceTypeG5Xlarge}
	offer := workerOfferingCheck{
		Region:   "us-west-1",
		SubnetAZ: map[string]string{"subnet-a": "us-west-1a", "subnet-b": "us-west-1b"},
		Lookup: func(context.Context, string) ([]string, map[string]struct{}, []ec2offer.GPUShape, error) {
			return []string{}, map[string]struct{}{"g4dn.xlarge": {}}, nil, nil
		},
	}
	_, _, _, err := runWorkerInstances(context.Background(), client, input, []string{"subnet-a", "subnet-b"}, offer)
	if err == nil {
		t.Fatal("expected error")
	}
	msg := err.Error()
	if !strings.Contains(msg, "g5.xlarge is not offered in us-west-1") || !strings.Contains(msg, "g4dn.xlarge") {
		t.Fatalf("err = %s", msg)
	}
	if strings.Contains(msg, "Request ID") || strings.Contains(msg, "operation error") || strings.Contains(msg, "req-1") {
		t.Fatalf("err = %s", msg)
	}
	if len(client.calls) != 1 {
		t.Fatalf("calls = %v", client.calls)
	}
}

func TestRunWorkerInstances_UnsupportedOtherAZ(t *testing.T) {
	client := &fakeRunInstancesClient{failures: map[string]error{
		"subnet-a": unsupportedError("req-1"),
	}}
	input := &ec2.RunInstancesInput{InstanceType: ec2types.InstanceTypeG5Xlarge}
	offer := workerOfferingCheck{
		Region:   "us-west-2",
		SubnetAZ: map[string]string{"subnet-a": "us-west-2a", "subnet-b": "us-west-2b"},
		Lookup: func(context.Context, string) ([]string, map[string]struct{}, []ec2offer.GPUShape, error) {
			return []string{"us-west-2b"}, map[string]struct{}{"g5.xlarge": {}}, nil, nil
		},
	}
	id, subnet, failover, err := runWorkerInstances(context.Background(), client, input, []string{"subnet-a", "subnet-b"}, offer)
	if err != nil {
		t.Fatal(err)
	}
	if id != "i-success" || subnet != "subnet-b" || failover != deployment.WorkerLaunchFailoverAvailability {
		t.Fatalf("id=%s subnet=%s failover=%s", id, subnet, failover)
	}
}

func TestRunWorkerInstances_UnsupportedNoSubnetAZ(t *testing.T) {
	client := &fakeRunInstancesClient{failures: map[string]error{
		"subnet-a": unsupportedError("req-1"),
	}}
	input := &ec2.RunInstancesInput{InstanceType: ec2types.InstanceTypeG5Xlarge}
	offer := workerOfferingCheck{
		Region:   "us-west-2",
		SubnetAZ: map[string]string{"subnet-a": "us-west-2a", "subnet-b": "us-west-2b"},
		Lookup: func(context.Context, string) ([]string, map[string]struct{}, []ec2offer.GPUShape, error) {
			return []string{"us-west-2c"}, map[string]struct{}{"g5.xlarge": {}}, nil, nil
		},
	}
	_, _, _, err := runWorkerInstances(context.Background(), client, input, []string{"subnet-a", "subnet-b"}, offer)
	if err == nil {
		t.Fatal("expected error")
	}
	msg := err.Error()
	for _, want := range []string{"us-west-2a", "us-west-2b", "us-west-2c", "project public subnets"} {
		if !strings.Contains(msg, want) {
			t.Fatalf("missing %q in %s", want, msg)
		}
	}
	if len(client.calls) != 1 {
		t.Fatalf("calls = %v", client.calls)
	}
}

func TestRunWorkerInstances_UnsupportedOfferedInAZ(t *testing.T) {
	client := &fakeRunInstancesClient{failures: map[string]error{
		"subnet-a": unsupportedError("req-1"),
		"subnet-b": unsupportedError("req-2"),
	}}
	input := &ec2.RunInstancesInput{InstanceType: ec2types.InstanceTypeG5Xlarge}
	offer := workerOfferingCheck{
		Region:   "us-west-2",
		SubnetAZ: map[string]string{"subnet-a": "us-west-2a"},
		Lookup: func(context.Context, string) ([]string, map[string]struct{}, []ec2offer.GPUShape, error) {
			return []string{"us-west-2a"}, map[string]struct{}{"g5.xlarge": {}}, nil, nil
		},
		WithRequestID: true,
	}
	_, _, _, err := runWorkerInstances(context.Background(), client, input, []string{"subnet-a", "subnet-b"}, offer)
	if err == nil {
		t.Fatal("expected error")
	}
	msg := err.Error()
	if !strings.Contains(msg, "EC2 rejected the g5.xlarge launch configuration in us-west-2a") || !strings.Contains(msg, "not supported") || !strings.Contains(msg, "Request ID: req-1") {
		t.Fatalf("err = %s", msg)
	}
	if strings.Contains(msg, "operation error") || strings.Contains(msg, "StatusCode") {
		t.Fatalf("err = %s", msg)
	}
	if len(client.calls) != 1 {
		t.Fatalf("calls = %v", client.calls)
	}
}

func TestRunWorkerInstances_UnsupportedLookupFailed(t *testing.T) {
	client := &fakeRunInstancesClient{failures: map[string]error{
		"subnet-a": unsupportedError("req-9"),
	}}
	input := &ec2.RunInstancesInput{InstanceType: ec2types.InstanceTypeG5Xlarge}
	offer := workerOfferingCheck{
		Region: "us-west-1",
		Lookup: func(context.Context, string) ([]string, map[string]struct{}, []ec2offer.GPUShape, error) {
			return nil, nil, nil, errors.New("describe failed")
		},
	}
	_, _, _, err := runWorkerInstances(context.Background(), client, input, []string{"subnet-a"}, offer)
	if err == nil {
		t.Fatal("expected error")
	}
	msg := err.Error()
	if !strings.Contains(msg, "EC2 rejected the g5.xlarge launch configuration in us-west-1") || strings.Contains(msg, "req-9") || strings.Contains(msg, "operation error") {
		t.Fatalf("err = %s", msg)
	}
}

func unsupportedError(requestID string) error {
	return &awshttp.ResponseError{
		ResponseError: &smithyhttp.ResponseError{
			Response: &smithyhttp.Response{Response: &http.Response{StatusCode: 400}},
			Err: &smithy.GenericAPIError{
				Code:    "Unsupported",
				Message: "The requested configuration is currently not supported. Please check the documentation for supported configurations.",
			},
		},
		RequestID: requestID,
	}
}

func TestIsInsufficientInstanceCapacityError(t *testing.T) {
	if !isInsufficientInstanceCapacityError(capacityError()) {
		t.Fatal("expected true for InsufficientInstanceCapacity")
	}
	if isInsufficientInstanceCapacityError(errors.New("other")) {
		t.Fatal("expected false for generic error")
	}
}

func vcpuLimitError() error {
	return &smithy.GenericAPIError{
		Code:    "VcpuLimitExceeded",
		Message: "You have requested more vCPU capacity than your current vCPU limit of 8 allows. Please visit http://aws.amazon.com/contact-us/ec2-request",
	}
}

func TestRunWorkerInstances_VcpuLimitExceededMessage(t *testing.T) {
	t.Parallel()
	client := &fakeRunInstancesClient{failures: map[string]error{
		"subnet-a": vcpuLimitError(),
	}}
	input := &ec2.RunInstancesInput{InstanceType: ec2types.InstanceTypeG4dnXlarge}
	_, _, _, err := runWorkerInstances(context.Background(), client, input, []string{"subnet-a"}, workerOfferingCheck{Region: "us-west-1"})
	if err == nil {
		t.Fatal("expected error")
	}
	msg := err.Error()
	if strings.Contains(msg, "ec2-request") || strings.Contains(msg, "RequestID") {
		t.Fatalf("unexpected SDK noise: %s", msg)
	}
	if !strings.Contains(msg, "L-DB2E81BA") {
		t.Fatalf("expected quota URL: %s", msg)
	}
}

func TestRunWorkerInstances_StagingTypeNoLongerOffered(t *testing.T) {
	client := &fakeRunInstancesClient{failures: map[string]error{"subnet-a": unsupportedError("req-1")}}
	input := &ec2.RunInstancesInput{InstanceType: "c6i.4xlarge"}
	offer := workerOfferingCheck{Region: "us-west-1", ModelStaging: true, SubnetAZ: map[string]string{"subnet-a": "us-west-1a"}, Lookup: func(context.Context, string) ([]string, map[string]struct{}, []ec2offer.GPUShape, error) {
		return []string{}, map[string]struct{}{"g5.xlarge": {}}, nil, nil
	}}
	_, _, _, err := runWorkerInstances(context.Background(), client, input, []string{"subnet-a"}, offer)
	if err == nil || !strings.Contains(err.Error(), "rerun `lvx deploy`") || strings.Contains(err.Error(), "GPU") {
		t.Fatalf("error = %v", err)
	}
}
