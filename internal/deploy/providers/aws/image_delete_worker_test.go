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
	"slices"
	"testing"

	"lvx-deploy/internal/types/common"
	"lvx-deploy/internal/types/state"

	"github.com/aws/smithy-go"
)

func TestTerminateImageBuildWorker_AlreadyAbsentConverges(t *testing.T) {
	p := &Provider{}
	var gotRegion string
	var gotInstanceIDs []string
	p.terminateStagingWorkersFn = func(_ context.Context, region string, instanceIDs []string) error {
		gotRegion = region
		gotInstanceIDs = append([]string(nil), instanceIDs...)
		return &smithy.GenericAPIError{Code: "InvalidInstanceID.NotFound", Message: "worker is gone"}
	}
	image := state.Image{Build: state.ImageBuild{Worker: &common.StagingWorkerSnapshot{InstanceID: "i-build0001"}}}

	if err := p.terminateImageBuildWorker(context.Background(), "us-west-2", image); err != nil {
		t.Fatalf("missing build worker should converge: %v", err)
	}
	if gotRegion != "us-west-2" || !slices.Equal(gotInstanceIDs, []string{"i-build0001"}) {
		t.Fatalf("terminate called with region=%q instance IDs=%v", gotRegion, gotInstanceIDs)
	}
}

func TestTerminateImageBuildWorker_UnexpectedFailurePropagates(t *testing.T) {
	p := &Provider{}
	want := errors.New("temporary EC2 failure")
	p.terminateStagingWorkersFn = func(context.Context, string, []string) error { return want }
	image := state.Image{Build: state.ImageBuild{Worker: &common.StagingWorkerSnapshot{InstanceID: "i-build0001"}}}

	if err := p.terminateImageBuildWorker(context.Background(), "us-west-2", image); !errors.Is(err, want) {
		t.Fatalf("terminate error = %v, want %v", err, want)
	}
}
