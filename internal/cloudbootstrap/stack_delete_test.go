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

package cloudbootstrap

import (
	"context"
	"errors"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	cfntypes "github.com/aws/aws-sdk-go-v2/service/cloudformation/types"
)

func TestCFNStackDeleter_DeleteBootstrapStack(t *testing.T) {
	t.Parallel()

	fake := &fakeStackAPI{
		stackName: BootstrapStackName("prj-test1234"),
		status:    cfntypes.StackStatusCreateComplete,
	}
	deleter := &CFNStackDeleter{
		NewClient: func(_ aws.Config) StackAPI { return fake },
		LoadConfig: func(context.Context, string, string) (aws.Config, error) {
			return aws.Config{}, nil
		},
	}

	err := deleter.DeleteBootstrapStack(context.Background(), StackDeleteRequest{
		StackName: BootstrapStackName("prj-test1234"),
		Region:    "us-west-2",
	})
	if err != nil {
		t.Fatalf("DeleteBootstrapStack: %v", err)
	}
	if fake.deleteCalls != 1 {
		t.Fatalf("deleteCalls = %d, want 1", fake.deleteCalls)
	}
}

func TestCFNStackDeleter_DeleteBootstrapStack_NoOpWhenMissing(t *testing.T) {
	t.Parallel()

	fake := &fakeStackAPI{}
	deleter := &CFNStackDeleter{
		NewClient: func(_ aws.Config) StackAPI { return fake },
		LoadConfig: func(context.Context, string, string) (aws.Config, error) {
			return aws.Config{}, nil
		},
	}

	if err := deleter.DeleteBootstrapStack(context.Background(), StackDeleteRequest{
		StackName: BootstrapStackName("prj-test1234"),
		Region:    "us-west-2",
	}); err != nil {
		t.Fatalf("DeleteBootstrapStack: %v", err)
	}
	if fake.deleteCalls != 0 {
		t.Fatalf("deleteCalls = %d, want 0", fake.deleteCalls)
	}
}

func TestCFNStackDeleter_DeleteBootstrapStack_AccessDenied(t *testing.T) {
	t.Parallel()

	fake := &fakeStackAPI{
		stackName:  BootstrapStackName("prj-test1234"),
		status:     cfntypes.StackStatusCreateComplete,
		shouldDeny: true,
	}
	deleter := &CFNStackDeleter{
		NewClient: func(_ aws.Config) StackAPI { return fake },
		LoadConfig: func(context.Context, string, string) (aws.Config, error) {
			return aws.Config{}, nil
		},
	}

	err := deleter.DeleteBootstrapStack(context.Background(), StackDeleteRequest{
		StackName: BootstrapStackName("prj-test1234"),
		Region:    "us-west-2",
	})
	if !errors.Is(err, ErrBootstrapDeletePrivileges) {
		t.Fatalf("expected ErrBootstrapDeletePrivileges, got %v", err)
	}
}
