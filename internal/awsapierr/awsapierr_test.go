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

package awsapierr

import (
	"errors"
	"fmt"
	"testing"

	"github.com/aws/smithy-go"
)

func TestNotFound(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		err  error
		want bool
	}{
		{nil, false},
		{errors.New("other"), false},
		{&smithy.GenericAPIError{Code: "InvalidVpcID.NotFound"}, true},
		{errors.New("operation error: not found"), true},
		{errors.New("NotFoundException"), true},
	} {
		if got := NotFound(tc.err); got != tc.want {
			t.Fatalf("NotFound(%v) = %v, want %v", tc.err, got, tc.want)
		}
	}
}

func TestDependencyInUse(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		err  error
		want bool
	}{
		{nil, false},
		{&smithy.GenericAPIError{Code: "DependencyViolation"}, true},
		{&smithy.GenericAPIError{Code: "InvalidGroup.InUse"}, true},
		{errors.New("resource is in use"), true},
	} {
		if got := DependencyInUse(tc.err); got != tc.want {
			t.Fatalf("DependencyInUse(%v) = %v, want %v", tc.err, got, tc.want)
		}
	}
}

func TestPermissionNotFound(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		err  error
		want bool
	}{
		{nil, false},
		{&smithy.GenericAPIError{Code: "InvalidPermission.NotFound"}, true},
		{&smithy.GenericAPIError{Code: "InvalidVpcID.NotFound"}, true},
	} {
		if got := PermissionNotFound(tc.err); got != tc.want {
			t.Fatalf("PermissionNotFound(%v) = %v, want %v", tc.err, got, tc.want)
		}
	}
}

func TestHasCode(t *testing.T) {
	t.Parallel()
	err := &smithy.GenericAPIError{Code: "NoSuchBucket"}
	if !HasCode(err, "NoSuchBucket") {
		t.Fatal("expected HasCode match on API error")
	}
	if HasCode(err, "Other") {
		t.Fatal("expected no match")
	}
	msgErr := fmt.Errorf("api error NoSuchKey: denied")
	if !HasCode(msgErr, "NoSuchKey") {
		t.Fatal("expected message fallback match")
	}
}
