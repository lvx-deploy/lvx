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
	"strings"
	"testing"

	"lvx-deploy/internal/types"
	"lvx-deploy/internal/types/state"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	s3types "github.com/aws/aws-sdk-go-v2/service/s3/types"
)

type projectBucketCleanupFake struct{}

func (projectBucketCleanupFake) ListObjectsV2(context.Context, *s3.ListObjectsV2Input, ...func(*s3.Options)) (*s3.ListObjectsV2Output, error) {
	return &s3.ListObjectsV2Output{Contents: []s3types.Object{{Key: aws.String("object")}}}, nil
}

func (projectBucketCleanupFake) DeleteObjects(context.Context, *s3.DeleteObjectsInput, ...func(*s3.Options)) (*s3.DeleteObjectsOutput, error) {
	return &s3.DeleteObjectsOutput{Errors: []s3types.Error{{Code: aws.String("AccessDenied")}}}, nil
}

func TestEmptyProjectStagingBucketReportsPartialDeleteFailure(t *testing.T) {
	err := emptyProjectStagingBucket(context.Background(), projectBucketCleanupFake{}, "project-bucket")
	if err == nil || !strings.Contains(err.Error(), "failed to delete objects from bucket project-bucket") || !strings.Contains(err.Error(), "AccessDenied") {
		t.Fatalf("expected actionable partial delete failure, got %v", err)
	}
}

func TestCollectWorkerTargets_DedupesSharedRole(t *testing.T) {
	awsState := &state.ProviderAWS{
		ModelWorkerInfra: state.WorkerInfra{
			IAMRoleName:         "shared-role",
			InstanceProfileName: "shared-profile",
			SGID:                "sg-1",
		},
		ImageBuildWorkerInfra: state.WorkerInfra{
			IAMRoleName:         "shared-role",
			InstanceProfileName: "shared-profile",
			SGID:                "sg-2",
		},
	}

	iamTargets := collectWorkerIAMTargets(awsState)
	if len(iamTargets) != 1 {
		t.Fatalf("expected 1 IAM target, got %d", len(iamTargets))
	}
	sgIDs := collectWorkerSGIDs(awsState)
	if len(sgIDs) != 2 {
		t.Fatalf("expected 2 SG IDs, got %d", len(sgIDs))
	}
}

func TestClearProjectShellState(t *testing.T) {
	stateProj := &state.Project{
		Provider: state.ProjectProvider{
			AWS: &state.ProviderAWS{
				Storage: state.Storage{BucketName: "bucket"},
				ModelWorkerInfra: state.WorkerInfra{
					IAMRoleName: "role",
					SGID:        "sg-1",
				},
				TempEC2Workers: state.StagingWorkers{
					ModelStaging: state.StagingWorkers{}.ModelStaging,
				},
			},
		},
	}
	clearProjectShellState(stateProj)
	awsState := stateProj.Provider.AWS
	if awsState.Storage.BucketName != "" || awsState.ModelWorkerInfra.Configured() {
		t.Fatal("expected shell state cleared")
	}
}

func TestShellDeleteDeployer_AuditReadinessSkipsWhenEmpty(t *testing.T) {
	d := NewShellDeleteDeployer(&Provider{}, &state.Project{
		Provider: state.ProjectProvider{AWS: &state.ProviderAWS{Region: "us-west-1"}},
	})
	ready := d.auditDeleteReadiness(nil)
	if !ready[types.StepAWSProjectStagingDrain] {
		t.Fatal("expected staging drain skipped when no shell resources")
	}
	if !ready[types.StepAWSProjectStorageDelete] {
		t.Fatal("expected storage delete skipped when no bucket")
	}
}

func TestShellDeleteDeployer_AuditReadinessRunsStorageDeleteWhenBucketInState(t *testing.T) {
	d := NewShellDeleteDeployer(&Provider{}, &state.Project{
		ID: "prj-test1234",
		Provider: state.ProjectProvider{AWS: &state.ProviderAWS{
			Region:    "us-west-2",
			AccountID: "123456789012",
			Storage:   state.Storage{BucketName: "lvx-deploy-123456789012-us-west-2-prj-test1234"},
		}},
	})
	d.bucketExistsFn = func(context.Context) (bool, error) { return true, nil }
	d.bucketEmptyFn = func(context.Context) (bool, error) { return false, nil }
	ready := d.auditDeleteReadiness(context.Background())
	if ready[types.StepAWSProjectStorageDelete] {
		t.Fatal("expected storage delete to run when bucket is recorded in state")
	}
}

func TestShellDeleteDeployer_EmptyBucketStillNeedsDeletion(t *testing.T) {
	d := NewShellDeleteDeployer(nil, &state.Project{Provider: state.ProjectProvider{AWS: &state.ProviderAWS{Storage: state.Storage{BucketName: "project-bucket"}}}})
	d.bucketExistsFn = func(context.Context) (bool, error) { return true, nil }
	d.bucketEmptyFn = func(context.Context) (bool, error) { return true, nil }
	ready := d.auditDeleteReadiness(context.Background())
	if !ready[types.StepAWSProjectStorageEmpty] || ready[types.StepAWSProjectStorageDelete] {
		t.Fatal("an empty existing bucket must still be deleted")
	}
}

func TestShellDeleteDeployer_AuditReadinessSkipsMissingBucket(t *testing.T) {
	d := NewShellDeleteDeployer(&Provider{}, &state.Project{
		ID: "prj-test1234",
		Provider: state.ProjectProvider{AWS: &state.ProviderAWS{
			Region:    "us-west-2",
			AccountID: "123456789012",
			Storage:   state.Storage{BucketName: "lvx-deploy-123456789012-us-west-2-prj-test1234"},
		}},
	})
	d.bucketExistsFn = func(context.Context) (bool, error) { return false, nil }
	ready := d.auditDeleteReadiness(context.Background())
	if !ready[types.StepAWSProjectStorageEmpty] || !ready[types.StepAWSProjectStorageDelete] {
		t.Fatal("expected storage steps skipped when the recorded bucket is already absent")
	}
}

func TestShellDeleteDeployer_ResolveBucketNameFromProject(t *testing.T) {
	d := NewShellDeleteDeployer(nil, &state.Project{
		ID: "prj-test1234",
		Provider: state.ProjectProvider{AWS: &state.ProviderAWS{
			AccountID: "123456789012",
			Region:    "us-west-2",
		}},
	})
	d.ensureBucketNameResolved()
	want := "lvx-deploy-123456789012-us-west-2-prj-test1234"
	if d.bucketName != want {
		t.Fatalf("bucketName = %q, want %q", d.bucketName, want)
	}
}

func TestProjectShellDescriptorBindings(t *testing.T) {
	d := &ShellDeleteDeployer{}
	ready := d.auditDeleteReadiness(t.Context())
	for _, step := range d.deleteSteps() {
		if step.fn == nil {
			t.Fatalf("missing execute %s", step.key)
		}
		if _, ok := ready[step.key]; !ok {
			t.Fatalf("missing readiness %s", step.key)
		}
	}
}
