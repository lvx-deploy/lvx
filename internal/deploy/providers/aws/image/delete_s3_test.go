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

package image

import (
	"context"
	"errors"
	"lvx-deploy/internal/deploy/deployment"
	"testing"

	"lvx-deploy/internal/types"
	"lvx-deploy/internal/types/state"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/s3"
)

func TestDeleteMissingResourceErrorsAreIdempotent(t *testing.T) {
	if !isImageNotFound(errors.New("InvalidAMIID.NotFound: image is gone")) {
		t.Fatal("expected missing AMI error to be idempotent")
	}
	if !isSnapshotNotFound(errors.New("InvalidSnapshot.NotFound: snapshot is gone")) {
		t.Fatal("expected missing snapshot error to be idempotent")
	}
}

type fakeImageProvider struct {
	purged   []string
	cfg      aws.Config
	ec2      EC2DeleteAPI
	s3Exists bool
	regions  []string
}

func (f *fakeImageProvider) ImageClients(region string) (Clients, error) {
	f.regions = append(f.regions, region)
	return Clients{EC2: f.ec2, S3: f}, nil
}
func (f *fakeImageProvider) HeadObject(context.Context, *s3.HeadObjectInput, ...func(*s3.Options)) (*s3.HeadObjectOutput, error) {
	if f.s3Exists {
		return &s3.HeadObjectOutput{}, nil
	}
	return nil, errors.New("NotFound")
}
func (f *fakeImageProvider) Config() any       { return f.cfg }
func (f *fakeImageProvider) ProjectID() string { return "prj-1" }

func (f *fakeImageProvider) PurgeImageBuildArtifacts(_ context.Context, _, imageID string) error {
	f.purged = append(f.purged, imageID)
	return nil
}

func TestDeleteDeployerPurgesS3(t *testing.T) {
	p := &fakeImageProvider{cfg: aws.Config{Region: "us-west-2"}}
	img := state.Image{Component: state.ComponentIDName("img-1", "i")}
	d := NewDeleteDeployer(p, img, "us-west-2", "bucket")
	p.s3Exists = true
	var purgeStatus state.Status
	d.SetDeleteStepObserver(func(event deployment.StepEvent) error {
		if event.StepKey == types.StepAWSImageS3Purge {
			purgeStatus = event.Status
		}
		return nil
	})

	if err := d.Delete(context.Background()); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	if purgeStatus != state.StatusSuccess {
		t.Fatalf("purge status = %s, want SUCCESS", purgeStatus)
	}
	if len(p.purged) != 1 || p.purged[0] != "img-1" {
		t.Fatalf("expected S3 purge, got %v", p.purged)
	}
}

func TestAuditDeleteReadinessDoesNotSkipDeregisterWithRootSnapshotIDs(t *testing.T) {
	p := &fakeImageProvider{cfg: aws.Config{Region: "us-west-2"}}
	img := state.Image{
		Component: state.ComponentIDName("img-1", "i"),
		Build: state.ImageBuild{
			Destination: state.ImageDestination{
				RootSnapshotIDs: []string{"snap-orphan"},
			},
		},
	}
	d := NewDeleteDeployer(p, img, "us-west-2", "bucket")
	ready := d.auditDeleteReadiness(context.Background())
	if ready[types.StepAWSImageDeregisterAMI] {
		t.Fatal("expected deregister step to run when root_snapshot_ids remain")
	}
}

func TestDeleteDeployerSkipsS3WhenBucketEmpty(t *testing.T) {
	p := &fakeImageProvider{cfg: aws.Config{Region: "us-west-2"}}
	img := state.Image{Component: state.ComponentIDName("img-1", "i")}
	d := NewDeleteDeployer(p, img, "us-west-2", "")
	var purgeStatus state.Status
	var purgeMessage string
	d.SetDeleteStepObserver(func(event deployment.StepEvent) error {
		if event.StepKey == types.StepAWSImageS3Purge {
			purgeStatus = event.Status
			purgeMessage = event.Message
		}
		return nil
	})
	if err := d.Delete(context.Background()); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	if purgeStatus != state.StatusSkipped {
		t.Fatalf("purge status = %s, want SKIPPED", purgeStatus)
	}
	if len(p.purged) != 0 {
		t.Fatalf("expected no purge, got %v", p.purged)
	}
	if purgeMessage == "" {
		t.Fatalf("expected skip reason on purge step")
	}
}

func TestDeleteDeployerSkipsS3WhenArtifactsGone(t *testing.T) {
	p := &fakeImageProvider{cfg: aws.Config{Region: "us-west-2"}}
	img := state.Image{Component: state.ComponentIDName("img-1", "i")}
	d := NewDeleteDeployer(p, img, "us-west-2", "bucket")
	p.s3Exists = false
	var purgeMessage string
	d.SetDeleteStepObserver(func(event deployment.StepEvent) error {
		if event.StepKey == types.StepAWSImageS3Purge {
			purgeMessage = event.Message
		}
		return nil
	})
	if err := d.Delete(context.Background()); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	if purgeMessage != "build artifacts already absent in S3" {
		t.Fatalf("purge message = %q", purgeMessage)
	}
}
